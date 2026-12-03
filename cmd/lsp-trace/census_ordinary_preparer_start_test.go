//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/json"
	app "lsp-trace/internal/applicationinventory"
	"lsp-trace/internal/publication"
	"testing"
)

func TestOrdinaryFolderPreparerProfile(t *testing.T) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	for _, k := range []string{censusCallerFDEnv, censusDurableCallerEnv, censusDurableStoreEnv} {
		t.Setenv(k, "")
	}
	ws, parent := censusF11Source(t, 1)
	var out, diag bytes.Buffer
	if rc := runCensusWithDependencies([]string{ws, "--publication-root", parent, "--acquisition-batches", "1", "--acquisition-bytes", "1073741824"}, &out, &diag, productionCensusRunnerDependencies()); rc != 0 {
		t.Fatal(rc, diag.String())
	}
	var view censusOwnerView
	censusF11Decode(t, out.Bytes(), &view)
	if view.Capability != "RETAINED_ACQUISITION_READY" || view.Enumeration == nil || view.Enumeration.Counts.Selected != 1 || view.Acquisition != nil || view.RetainedInput != nil || view.TaskID != "" {
		t.Fatal("creation spent or switched profile", view)
	}
	root, e := publication.OpenRoot(view.Store)
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(context.Background(), root, "inventory-run-"+view.RunID+".json", 16384)
	var h struct {
		Content struct{ State publication.StoredObject }
	}
	if e != nil || json.Unmarshal(raw, &h) != nil || !h.Content.State.Valid() {
		t.Fatal("missing config", e)
	}
	b, e := publication.ReadObject(root, "inventory-owned-config-", h.Content.State)
	var c app.OwnedInventoryConfig
	if e != nil || json.Unmarshal(b, &c) != nil || c.Schema != "lsp-trace.inventory-retained-config.v1" || c.SelectedProfile != nil || c.AcquisitionLimits == nil || !c.AcquisitionLimits.PrepareFirst {
		t.Fatal("not new ordinary retained profile", e)
	}
}
