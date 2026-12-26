package graphprovenance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"lsp-trace/internal/acquisition"
	mr "lsp-trace/internal/adr0011methodresult"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/lspwire"
	"lsp-trace/internal/manageddiagnostic"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
	"lsp-trace/sessionruntime"
)

func smallNativeInput(t *testing.T, budget int) (NativeCaptureInput, acquisition.Result) {
	t.Helper()
	uri := "file:///native-work/a.go"
	line, char := uint32(0), uint32(0)
	item := lsp.CallHierarchyItem{Name: "a", URI: uri, Kind: 12, Range: lsp.Range{End: lsp.Position{Character: 4}}, SelectionRange: lsp.Range{End: lsp.Position{Character: 1}}}
	wire := acquisition.NewWireClient(func(_ context.Context, r acquisition.WireRequest) (json.RawMessage, error) {
		if r.Method == "textDocument/prepareCallHierarchy" {
			return json.Marshal([]lsp.CallHierarchyItem{item})
		}
		return json.RawMessage(`[]`), nil
	})
	supplied := 0
	client := acquisition.WithDocumentSupply(wire, func(_ context.Context, c acquisition.AcquisitionContext, l acquisition.Locator) (acquisition.Supply, error) {
		supplied++
		s := acquisition.Supply{URI: l.URI, LanguageID: "go"}
		if supplied == 3 {
			return s, nil
		}
		body := []byte{}
		method := "textDocument/didOpen"
		var params []byte
		if supplied == 1 {
			params, _ = json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "languageId": "go", "version": supplied, "text": string(body)}})
		} else {
			method = "textDocument/didChange"
			params, _ = json.Marshal(map[string]any{"textDocument": map[string]any{"uri": l.URI, "version": supplied}, "contentChanges": []map[string]any{{"text": string(body)}}})
		}
		s.Observation, _ = json.Marshal(sessionruntime.DocumentSupply{Classification: Supplied, SessionID: c.SessionID, Generation: c.Generation, URI: l.URI, DocumentVersion: supplied, Method: method, Content: body, Params: params})
		return s, nil
	})
	q := acquisition.Request{RootTraversalPolicy: acquisition.CensusFrontiersV1, CompletionPolicy: acquisition.CensusEvidenceV1, Mode: acquisition.Slice, Context: acquisition.AcquisitionContext{ID: "native", SessionID: "session", Generation: 9007199254740993, PositionEncoding: "utf-16"}, Root: acquisition.Target{ID: "root", Locator: acquisition.Locator{URI: uri, Line: &line, Character: &char}, DownDepth: 1, UpDepth: 1}, Limits: acquisition.Limits{MaxNodes: 20, MaxEvidenceBytes: budget, MaxPathWork: 100, MaxResponseBytes: 10000, MaxMessages: 64, Timeout: time.Second, RequestTimeout: time.Second}}
	for i, id := range []string{"again", "unknown"} {
		locator := q.Root.Locator
		position := uint32(i + 1)
		locator.Character = &position
		q.RequiredTargets = append(q.RequiredTargets, acquisition.Target{ID: id, Locator: locator})
	}
	r, n, err := acquisition.AcquireNativeReplay(context.Background(), client, q, nil, AdmitManagedReplaySupply)
	if err != nil {
		t.Fatal(err)
	}
	cache, path := n.Interruptions()
	return NativeCaptureInput{Replay: acquisition.ReplayInput{Request: q, Policy: r.Policy, Records: r.Requests, CacheStops: cache, PathStop: path}, WorkspaceURI: "file:///native-work", Enrichment: V5Enrichment{ServerCommand: "controlled"}, Diagnostics: unavailableDiagnostics()}, r
}
func TestNativeRecordByteStopsVersionsAndDiagnostics(t *testing.T) {
	for _, budget := range []int{0, 1, 100, 1000, 10000} {
		t.Run(fmt.Sprint(budget), func(t *testing.T) {
			in, want := smallNativeInput(t, budget)
			_, root := nativeRoot(t)
			if budget == 10000 {
				in.Diagnostics = manageddiagnostic.QueryResult{Status: manageddiagnostic.QueryAvailable, EvictedRecords: 3}
				for i := 1; i <= MaxDiagnosticRecords+1; i++ {
					d := manageddiagnostic.RecordCapabilityCheck(manageddiagnostic.CapabilityObservation{SessionID: in.Replay.Request.Context.SessionID, Generation: in.Replay.Request.Context.Generation, Sequence: uint64(i), Supported: true})
					d.Read.State, d.Write.State = manageddiagnostic.IOUnavailable, manageddiagnostic.IOUnavailable
					in.Diagnostics.Records = append(in.Diagnostics.Records, d)
				}
			}
			parent, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
			if err != nil {
				t.Fatal(err)
			}
			got, err := OpenNativeRecord(context.Background(), root, parent, NativeRetentionLimits{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			sameNativeViews(t, want, got.Views)
			if got.Record.Intent.Request.Context.Generation != 9007199254740993 {
				t.Fatal("large generation rounded")
			}
			if budget == 10000 {
				var observations []*acquisition.SourceObservation
				for _, o := range got.Record.Operations {
					if o.Observation.Source != nil {
						observations = append(observations, o.Observation.Source)
					}
				}
				if len(observations) != 3 || observations[0].Version == nil || *observations[0].Version != 1 || observations[1].Version == nil || *observations[1].Version != 2 || observations[2].Version != nil || observations[2].Content != nil || *observations[0].Content != *observations[1].Content || observations[0].Content.ByteLength != 0 {
					t.Fatal("equal empty sources/version ambiguity collapsed", observations)
				}
				d := got.Record.Diagnostics
				if d.EvictedRecords != 3 || d.OmittedRecords != 1 || len(d.Records) != MaxDiagnosticRecords {
					t.Fatal("bounded diagnostics lost", d)
				}
			}
		})
	}
}

func TestNativeRecordOwnedProtocolCorrespondence(t *testing.T) {
	in, want := nativeFixture(t)
	delta := 0
	var supplied sessionruntime.DocumentSupply
	for i := range in.Replay.Records {
		r := &in.Replay.Records[i]
		r.Before.EvidenceBytes += delta
		if r.Method == "source/prepareDocument" && r.Outcome == "SUCCESS" {
			var s acquisition.Supply
			_ = json.Unmarshal(r.Response, &s)
			_ = json.Unmarshal(s.Observation, &supplied)
		}
		if r.Outcome != "SUCCESS" || (r.Method != "textDocument/definition" && r.Method != "textDocument/references") {
			continue
		}
		var d acquisition.DefinitionObservation
		_ = json.Unmarshal(r.Response, &d)
		var pair struct{ ResultBase64 []byte }
		_ = json.Unmarshal(d.Pair, &pair)
		key := lspwire.RequestKey{Generation: r.Context.Generation, ID: uint64(i + 1)}
		p := sessionruntime.OwnedMethodPair{SessionID: r.Context.SessionID, Generation: r.Context.Generation, Key: key, Method: r.Method, Params: r.Params, Result: pair.ResultBase64, Source: &sessionruntime.OwnedDocumentBinding{URI: supplied.URI, Version: 1, SHA256: nativeIdentity(supplied.Content).Digest}, Write: sessionruntime.RequestWriteObservation{SessionID: r.Context.SessionID, Generation: r.Context.Generation, Key: key, Method: r.Method, FrameBytes: 10, FrameSHA256: nativeIdentity([]byte("write")).Digest}, Read: sessionruntime.ResponseReadObservation{SessionID: r.Context.SessionID, Generation: r.Context.Generation, Key: key, FrameBytes: 10, FrameSHA256: nativeIdentity([]byte("read")).Digest}}
		raw, err := mr.BuildOwnerPairCanonical(p)
		if err != nil {
			t.Fatal(err)
		}
		d.Pair = raw
		encoded, _ := json.Marshal(d)
		change := len(encoded) - len(r.Response)
		r.Response = encoded
		r.EvidenceBytes += change
		delta += change
	}
	_, root := nativeRoot(t)
	ref, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	sameNativeViews(t, want, got.Views)
	sourceID := ""
	for _, o := range got.Record.Operations {
		if o.Observation.Source != nil {
			sourceID = o.Observation.ID
			break
		}
	}
	changed := false
	for i := range got.Record.Operations {
		o := &got.Record.Operations[i].Observation
		if o.ProtocolKind == "LSP_LOCATION_PAIR" && o.ProtocolSourceID != sourceID {
			o.ProtocolSourceID = sourceID
			changed = true
			break
		}
	}
	if !changed {
		t.Fatal("fixture needs equal-metadata distinct source predecessors")
	}
	raw, _ := json.Marshal(got.Record)
	bad, err := publication.StoreObjectContext(context.Background(), root, nativeRecordPrefix, raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = OpenNativeRecord(context.Background(), root, bad, NativeRetentionLimits{}, nil); err == nil {
		t.Fatal("moved equal-metadata source occurrence accepted")
	}
}

func TestNativeRecordExactSymbolObjectFreshReopen(t *testing.T) {
	in, want := nativeFixture(t)
	_, root := nativeRoot(t)
	parent, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenNativeRecord(context.Background(), root, parent, NativeRetentionLimits{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sourceobject.NewUnbounded(root)
	if err != nil {
		t.Fatal(err)
	}
	prior := ""
	changed := false
	for i := range got.Record.Operations {
		row := &got.Record.Operations[i]
		if row.Observation.Source != nil {
			prior = row.Observation.ID
		}
		if row.Observation.Method != "textDocument/documentSymbol" {
			continue
		}
		object, e := store.Get(row.Protocol.Identity)
		if e != nil {
			t.Fatal(e)
		}
		raw := append([]byte(" \n"), object.Bytes...)
		id, e := store.Publish(raw)
		if e != nil {
			t.Fatal(e)
		}
		row.Protocol = &NativeObjectRef{Role: NativeProtocol, Identity: id}
		row.Observation.ProtocolKind = "LSP_DOCUMENT_SYMBOL_RESULT"
		row.Observation.ProtocolSourceID = prior
		changed = true
	}
	if !changed {
		t.Fatal("no symbol observation")
	}
	raw, _ := json.Marshal(got.Record)
	parent, err = publication.StoreObjectContext(context.Background(), root, nativeRecordPrefix, raw)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenNativeRecord(context.Background(), root, parent, NativeRetentionLimits{}, func(role NativeObjectRole, _ sourceobject.Identity) {
		if role == NativeSourceBody {
			t.Fatal("symbol fallback fetched source")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	sameNativeViews(t, want, reopened.Views)
	for _, row := range reopened.Record.Operations {
		if row.Observation.ProtocolKind == "LSP_DOCUMENT_SYMBOL_RESULT" {
			object, e := store.Get(row.Protocol.Identity)
			if e != nil || !bytes.HasPrefix(object.Bytes, []byte(" \n")) {
				t.Fatal("exact protocol normalized away", e)
			}
		}
	}
	if !reflect.DeepEqual(got.Record.PostTraversal, reopened.Record.PostTraversal) {
		t.Fatal("post-traversal metadata changed")
	}
}
