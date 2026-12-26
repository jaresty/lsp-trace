package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/publication"
	inv "lsp-trace/inventory"
)

// Quotas were host-only fields, never part of the persisted v3 authority.
func TestInventoryReferenceNoQuotaSurface(t *testing.T) {
	for _, field := range []string{"MaxCarrierBytes", "MaxObjectBytes", "MaxReadBytes"} {
		if _, ok := reflect.TypeOf(inv.ReferenceDependencies{}).FieldByName(field); ok {
			t.Errorf("retired dependency field %s remains", field)
		}
	}
	if _, ok := reflect.TypeOf(inv.View{}).FieldByName("ReferencePolicies"); ok {
		t.Error("retired policy output remains")
	}
	var out, diagnostic bytes.Buffer
	if code := runInventory(t.Context(), []string{"--help"}, nil, &out, &diagnostic); code != 0 {
		t.Fatal(diagnostic.String())
	}
	for _, flag := range []string{"--carrier-max-bytes", "--source-object-max-bytes", "--source-read-max-bytes"} {
		if strings.Contains(out.String(), flag) {
			t.Errorf("help advertises retired flag %s", flag)
		}
	}
}

func TestInventoryReferenceRetiredQuotaFlags(t *testing.T) {
	f := newReferenceFixture(t)
	// An invalid global config must never be consulted for retired flags.
	config := configureGlobalFixture(t, f.root, "")
	if err := os.WriteFile(config, []byte("not valid TOML"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--carrier-max-bytes", "--source-object-max-bytes", "--source-read-max-bytes"} {
		for _, value := range []string{"1", "0", "-1", "not-a-number", "18446744073709551616"} {
			var out, diagnostic bytes.Buffer
			args := []string{flag, value, "read", filepath.Dir(f.path), string(f.run)}
			if code := runInventory(t.Context(), args, nil, &out, &diagnostic); code == 0 || out.Len() != 0 || !strings.Contains(diagnostic.String(), "unsupported inventory command") {
				t.Errorf("retired flag reached configuration/state: %s %s: %s", flag, value, &diagnostic)
			}
		}
	}
	after, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("retired flag changed snapshot", err)
	}
	if _, err := os.Lstat(f.path + ".inventory-writer"); !os.IsNotExist(err) {
		t.Fatal("retired flag acquired state", err)
	}
}

func TestInventoryReferenceHistoricalQuotaFailure(t *testing.T) {
	f := newReferenceFixture(t)
	configureGlobalFixture(t, f.root, "")
	raw, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot referenceTestEnvelope
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	// Historical failure strings are data, not a currently executable policy.
	const failure = "inventory: reference policy limit"
	snapshot.State.Status, snapshot.State.Failure = "failed", failure
	write := func() []byte {
		t.Helper()
		body, err := json.Marshal(snapshot.State)
		if err != nil {
			t.Fatal(err)
		}
		snapshot.Digest = inventoryDigest(body)
		raw, err := json.Marshal(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return raw
	}
	before := write()
	var out, diagnostic bytes.Buffer
	if code := runInventory(t.Context(), []string{"read", filepath.Dir(f.path)}, nil, &out, &diagnostic); code != 0 {
		t.Fatal("historical failure unreadable", diagnostic.String())
	}
	var view inv.View
	if err := json.Unmarshal(out.Bytes(), &view); err != nil || view.Status != "failed" || view.Failure != failure || view.Run != f.run {
		t.Fatal("historical failure relabeled", err, out.String())
	}
	after, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("historical snapshot rewritten", err)
	}
	snapshot.State.Status = "ready"
	write()
	if _, err := inv.ReopenReference(f.path, f.deps); err == nil {
		t.Fatal("historical failure admitted as success")
	}
}

func TestInventoryReferenceFormerLimitBytes(t *testing.T) {
	f := newReferenceFixture(t)
	configureGlobalFixture(t, f.root, "") // no provider profile; workspace already removed
	before, err := os.ReadFile(f.path)
	if err != nil {
		t.Fatal(err)
	}
	// Each of these small fixtures exceeded the former explicit quota of one
	// byte. No large allocation is needed to witness quota-free exact retention.
	carrier, err := publication.ReadObject(f.deps.Artifacts, "inventory-provider-", f.batch.Reference.Acquisition)
	if err != nil || len(f.raw) <= 1 || len(carrier) <= 1 {
		t.Fatal("former carrier limit fixture", err)
	}
	retained, objects, err := provider.RetainRecord(f.record)
	if err != nil || !reflect.DeepEqual(retained, f.retained) {
		t.Fatal("retained identities changed", err)
	}
	var total uint64
	for _, want := range objects {
		got, err := f.store.Get(want.Identity)
		if err != nil || got.Identity != want.Identity || !bytes.Equal(got.Bytes, want.Bytes) {
			t.Fatal("exact object bytes changed", err)
		}
		total += uint64(len(got.Bytes))
	}
	if total <= 1 || f.retained.State.ByteLength <= 1 {
		t.Fatal("former object/read limit fixture")
	}
	task := f.first(t)
	members := make([]string, 0, len(f.batch.Reference.Members))
	selectedURIs := map[string]bool{}
	for _, m := range f.batch.Reference.Members {
		members = append(members, m.ID)
		if m.Status != "UNAVAILABLE" {
			selectedURIs[m.URI] = true
		}
	}
	var verified []string
	for uri := range selectedURIs {
		verified = append(verified, uri)
	}
	sort.Strings(verified)
	for _, selection := range []inv.Selection{{Export: &inv.ReferenceExportRequest{}}, {Packet: &inv.PacketRequest{Task: task, Members: members, Page: inv.PageRequest{Size: 100}}}} {
		raw, err := json.Marshal(selection)
		if err != nil {
			t.Fatal(err)
		}
		var out, diagnostic bytes.Buffer
		if code := runInventory(context.Background(), []string{"read", filepath.Dir(f.path), string(f.run), "-"}, bytes.NewReader(raw), &out, &diagnostic); code != 0 {
			t.Fatal("provider-free canonical read", diagnostic.String())
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(out.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		if _, exists := fields["ReferencePolicies"]; exists {
			t.Fatal("retired policy output emitted")
		}
		var view inv.View
		if err := json.Unmarshal(out.Bytes(), &view); err != nil || view.Run != f.run || view.Status != "ready" || view.ReferenceValidation != "GLOBAL_SEMANTIC_CORRESPONDENCE_VALIDATED; SOURCE_CONTENT_VALIDATION_SELECTED_ONLY" {
			t.Fatal("v3 read lost identity or validation", err)
		}
		if selection.Packet != nil && (view.Packet == nil || !reflect.DeepEqual(view.ReferenceContentVerified, verified)) {
			t.Fatal("selected source verification lost")
		}
	}
	after, err := os.ReadFile(f.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("v3 read migrated snapshot", err)
	}
}
