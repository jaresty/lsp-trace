package retainedoperation

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	gp "lsp-trace/internal/graphprovenance"
	"lsp-trace/internal/publication"
	ri "lsp-trace/internal/retainedinspection"
	rm "lsp-trace/internal/retainedmanifest"
	rp "lsp-trace/internal/retainedprojection"
	nativefixture "lsp-trace/internal/retainedprojectiontestfixture"
	rr "lsp-trace/internal/retainedresolver"
	"lsp-trace/internal/sourceobject"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeInspectionRoleReadsAndDependencies(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	parent, ref := nativefixture.MixedReferenceParentOptions(t, nativefixture.MixedReferenceOptions{Notification: true, ZeroVersion: true, Generation: 9007199254740993}, root)
	manifest, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := rm.CheckMetadataV2(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if m.Generation != 9007199254740993 || len(m.Namespaces) != 1 {
		t.Fatal("native identity/exact generation")
	}
	zero := false
	for _, o := range m.Observations {
		if o.DocumentVersion != nil && *o.DocumentVersion == 0 {
			zero = true
		}
	}
	if !zero {
		t.Fatal("explicit zero version lost")
	}
	body := []byte("func A() { B() }\n\nfunc B() {}\n\nfunc Ghost() {}\n\n\n\nx\n\n\n")
	for _, raw := range [][]byte{manifest, parent} {
		quoted, _ := json.Marshal(string(body))
		if bytes.Contains(raw, quoted) || bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(body))) || bytes.Contains(raw, []byte("graph-provenance.v2")) {
			t.Fatal("embedded source or legacy carrier")
		}
	}
	request := ri.MixedRequest{Mode: ri.MixedMode, Manifest: string(manifest), Validation: "METADATA", Body: "OMIT", Selections: []ri.MixedSelection{}}
	gets := map[string]int{}
	observe := func(role gp.NativeObjectRole, id sourceobject.Identity) { gets[string(role)+":"+id.Digest]++ }
	if _, err = rp.ProjectNativeObserved(t.Context(), request, nil, nil, observe); err != nil || len(gets) != 0 {
		t.Fatal("metadata performed Gets", err, gets)
	}
	var record gp.NativeRecord
	if err = json.Unmarshal(parent, &record); err != nil {
		t.Fatal(err)
	}
	expected := map[string]bool{}
	var protocol *gp.NativeObjectRef
	for _, row := range record.Operations {
		if row.Protocol != nil {
			expected[string(row.Protocol.Role)+":"+row.Protocol.Identity.Digest] = true
			protocol = row.Protocol
		}
	}
	request.Validation = "SEMANTIC"
	if _, err = rp.ProjectNativeObserved(t.Context(), request, root, nil, observe); err != nil {
		t.Fatal(err)
	}
	if len(gets) != len(expected) {
		t.Fatal("semantic Get roles differ", gets, expected)
	}
	for key := range expected {
		if gets[key] != 1 {
			t.Fatal("protocol Get not deduplicated", key, gets[key])
		}
	}
	chosen := m.Observations[0]
	if chosen.Source == nil {
		t.Fatal("fixture source absent")
	}
	for _, b := range m.Bindings {
		if b.Range != nil {
			request.Selections = append(request.Selections, ri.MixedSelection{BindingID: b.ID, ObservationID: chosen.ID})
		}
	}
	request.Body = "INCLUDE"
	gets = map[string]int{}
	if _, err = rp.ProjectNativeObserved(t.Context(), request, root, nil, observe); err != nil {
		t.Fatal(err)
	}
	if gets[string(gp.NativeSourceBody)+":"+chosen.Source.Digest] != 1 || len(gets) != len(expected)+1 {
		t.Fatal("selected Get not once", gets)
	}
	for key := range expected {
		if gets[key] != 1 {
			t.Fatal("repeated semantic Get", key)
		}
	}
	// Caller-mutable snapshots cannot mint membership.
	fake := gp.NativeOpened{Record: record}
	if gp.NativeSourceMember(fake, *chosen.Source) {
		t.Fatal("forged native selection capability")
	}
	sourcePath := filepath.Join(path, strings.TrimPrefix(chosen.Source.Digest, "sha256:"))
	if err = os.Remove(sourcePath); err != nil {
		t.Fatal(err)
	}
	raw, err := rp.ProjectNativeObserved(t.Context(), request, root, nil, observe)
	if err != nil || !bytes.Contains(raw, []byte(`"state":"UNAVAILABLE"`)) {
		t.Fatal("missing selected source", err)
	}
	request.Body = "OMIT"
	if _, err = rp.ProjectNativeObserved(t.Context(), request, root, nil, observe); err != nil {
		t.Fatal("semantic replay required source", err)
	}
	if protocol == nil {
		t.Fatal("fixture has no protocol")
	}
	protocolPath := filepath.Join(path, strings.TrimPrefix(protocol.Identity.Digest, "sha256:"))
	original, err := os.ReadFile(protocolPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []bool{true, false} {
		if corrupt {
			err = os.WriteFile(protocolPath, []byte("corrupt"), 0600)
		} else {
			err = os.Remove(protocolPath)
		}
		if err != nil {
			t.Fatal(err)
		}
		if raw, err = rp.ProjectNativeObserved(t.Context(), request, root, nil, observe); err == nil || raw != nil {
			t.Fatal("unavailable protocol admitted", corrupt)
		}
		request.Validation = "METADATA"
		if _, err = rp.ProjectNativeObserved(t.Context(), request, nil, nil, func(gp.NativeObjectRole, sourceobject.Identity) { t.Fatal("metadata Get") }); err != nil {
			t.Fatal(err)
		}
		request.Validation = "SEMANTIC"
	}
	if err = os.WriteFile(protocolPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	raw, err = rp.ProjectNativeObserved(ctx, request, root, nil, func(gp.NativeObjectRole, sourceobject.Identity) { cancel() })
	if raw != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancel delivered success", err)
	}
	if err = root.ValidatePrivate(); err != nil {
		t.Fatal("borrowed root closed", err)
	}
	if err = os.Remove(filepath.Join(path, rm.MixedParentPrefix+ref.ID+".json")); err != nil {
		t.Fatal(err)
	}
	if _, err = rp.ProjectNativeObserved(t.Context(), request, root, nil, nil); !rr.IsCode(err, rr.CodeParentMissing) {
		t.Fatal("typed missing parent", err)
	}
}

func TestNativeExportRejectsNonNativeParentWithoutWrites(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ref, err := publication.StoreObjectContext(t.Context(), root, gp.NativeRecordPrefix, []byte(`{"format":"lsp-trace.graph-provenance.v5"}`))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ExportNativeReference(t.Context(), root, ref, MixedRetentionLimits{})
	if err == nil || raw != nil {
		t.Fatal("non-native parent admitted")
	}
	files, err := os.ReadDir(path)
	if err != nil || len(files) != 1 {
		t.Fatal("invalid export wrote dependencies", err)
	}
}
