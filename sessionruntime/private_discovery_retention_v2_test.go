package sessionruntime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Pure query-integrity models never mint a token or claim an executed request.
func TestPrivateRetainedOriginalV2QueryIntegrityPure(t *testing.T) {
	model := func() (*privateDiscoveryOwnedMethods, PrivateDirectionalEvidenceViewV2) {
		source := DocumentSupply{URI: "file:///one.go", SessionID: "s", Generation: 1, DocumentVersion: 1, Content: []byte("x"), Classification: "LSP_SUPPLIED", Method: "textDocument/didOpen"}
		pair := OwnedMethodPair{Method: "textDocument/documentSymbol", SessionID: "s", Generation: 1, Source: &OwnedDocumentBinding{URI: source.URI, Version: source.DocumentVersion, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(source.Content))}}
		pair.Key.ID = 1
		pair.Key.Generation = 1
		deadline := time.Now().Add(time.Second)
		line, character := uint32(0), uint32(0)
		s := &privateDiscoveryOwnedMethods{sessionID: "s", generation: 1, workspace: "w", deadline: deadline, sources: map[string]*DocumentSupply{source.URI: &source}, pairs: []OwnedMethodPair{pair}}
		v := PrivateDirectionalEvidenceViewV2{Supply: source, Session: SessionLeaseRequest{SessionID: "s", Generation: 1, Workspace: "w"}, Request: DirectionalCallHierarchyRequestPrivate{SessionID: "s", Generation: 1, URI: source.URI, Line: &line, Character: &character, Deadline: deadline}}
		return s, v
	}
	for _, name := range []string{"matching-model", "query-generation", "query-URI", "querySupply-generation", "shared-content-alias", "captured-source-digest"} {
		t.Run(name, func(t *testing.T) {
			s, v := model()
			if !nativeCallsQueryIntegrityV2(s, v) {
				t.Fatal("model baseline")
			}
			switch name {
			case "query-generation":
				v.Request.Generation++
			case "query-URI":
				v.Request.URI = "file:///other.go"
			case "querySupply-generation":
				v.Supply.Generation++
			case "shared-content-alias":
				v.Supply.Content[0] = 'y'
			case "captured-source-digest":
				s.pairs[0].Source.SHA256 = "wrong"
			}
			if nativeCallsQueryIntegrityV2(s, v) != (name == "matching-model") {
				t.Fatal("query integrity mismatch")
			}
		})
	}
}

// Synthetic private states below exercise token mechanics only. They do not
// establish actual origin; the real two-acquisition inventory pilot does that.
func TestPrivateRetainedOriginalV2PureMechanism(t *testing.T) {
	for _, body := range []string{`{}`, `{"state":{"view":{"OperationID":"forged"}}}`, `{"OperationID":"forged","Requests":[]}`} {
		var token PrivateRetainedDirectionalOriginalV2
		if json.Unmarshal([]byte(body), &token) != nil {
			t.Fatal("fixture JSON")
		}
		if _, e := token.Take(context.Background()); e == nil {
			t.Fatal("JSON minted a token")
		}
	}
	t.Run("copied-token-one-shot", func(t *testing.T) {
		token := PrivateRetainedDirectionalOriginalV2{&privateRetainedDirectionalOriginalV2{deadline: time.Now().Add(time.Second)}}
		copy := token
		if _, e := token.Take(context.Background()); e != nil {
			t.Fatal("mechanism fixture", e)
		}
		if _, e := copy.Take(context.Background()); e == nil {
			t.Fatal("copy replay")
		}
	})
	t.Run("expired", func(t *testing.T) {
		token := PrivateRetainedDirectionalOriginalV2{&privateRetainedDirectionalOriginalV2{deadline: time.Now().Add(-time.Second)}}
		if _, e := token.Take(context.Background()); e == nil || !token.state.used.Load() {
			t.Fatal("expired token revived")
		}
	})
	t.Run("cancelled-is-spent", func(t *testing.T) {
		token := PrivateRetainedDirectionalOriginalV2{&privateRetainedDirectionalOriginalV2{deadline: time.Now().Add(time.Second)}}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, e := token.Take(ctx); e == nil || !token.state.used.Load() {
			t.Fatal("cancelled token not spent")
		}
		if _, e := token.Take(context.Background()); e == nil {
			t.Fatal("cancelled token replay")
		}
	})
	t.Run("failed-old-transfer-cannot-be-rescued", func(t *testing.T) {
		owner := PrivateDiscoveryOwnedMethods{&privateDiscoveryOwnedMethods{deadline: time.Now().Add(time.Second), pairs: []OwnedMethodPair{{}}, calls: []privateDiscoveryOwnedCall{{}}}}
		if _, err := owner.TakeNativeCalls(context.Background(), 0); err == nil || !owner.state.nativeTaken[0] {
			t.Fatal("old refusal fixture")
		}
		if _, err := owner.TakeNativeCallsForRetentionV2(context.Background(), 0); err == nil {
			t.Fatal("rescued old failed transfer")
		}
	})
	t.Run("zero-owner", func(t *testing.T) {
		var owner PrivateDiscoveryOwnedMethods
		if owner.NativeCallsSourceClosedV2(context.Background(), 0) {
			t.Fatal("zero closure")
		}
		if _, e := owner.TakeNativeCallsForRetentionV2(context.Background(), 0); e == nil {
			t.Fatal("zero owner minted")
		}
	})
}
