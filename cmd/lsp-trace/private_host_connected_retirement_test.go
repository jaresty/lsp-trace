//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRetiredConnectedInventoryController(t *testing.T) {
	for _, action := range []string{"setup", "register", "wait", "respond", "run", "fail", "finalize"} {
		t.Run(action, func(t *testing.T) {
			path, q := inventoryTestConfig(t)
			q.Inventory.Manifest.Provenance = "connected-inventory-v1:{}"
			inventoryTestSeal(&q)
			inventoryTestWrite(t, path, q)
			raw, _ := json.Marshal(q)
			var out, diag bytes.Buffer
			args := []string{action, path, "sha256:" + strings.Repeat("a", 64)}
			if action == "setup" {
				args = args[:2]
			}
			var code int
			if action == "finalize" {
				code = applicationFinalizeDispatch(args, bytes.NewReader(nil), &out, &diag)
			} else {
				code = runApplicationInventoryControllerV3(args, raw, bytes.NewReader(nil), &out, &diag, nil, nil)
			}
			if code == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "CONNECTED_INVENTORY_RETIRED") {
				t.Fatalf("retired controller: code=%d out=%s diagnostic=%s", code, &out, &diag)
			}
			if _, err := os.Stat(q.Configuration.Store); !os.IsNotExist(err) {
				t.Fatalf("retired controller touched store: %v", err)
			}
		})
	}
}

func TestRetiredConnectedInventoryControllerAuthorization(t *testing.T) {
	q := ownerCommandDataV3(t)
	q.Inventory.NativeOwners[0].ExpectedSourceAuthorization = "sha256:" + strings.Repeat("a", 64)
	ownerCommandSealV3(t, &q)
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	var out, diag bytes.Buffer
	code := runApplicationInventoryControllerV3([]string{"setup", "unused"}, raw, bytes.NewReader(nil), &out, &diag, nil, nil)
	if code == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "CONNECTED_INVENTORY_RETIRED") {
		t.Fatalf("authorization retirement: %d %s", code, &diag)
	}
	if _, err := os.Stat(q.Configuration.Store); !os.IsNotExist(err) {
		t.Fatalf("store accessed: %v", err)
	}
}

func TestRetiredConnectedInventoryFinalizeAuthorization(t *testing.T) {
	path, q := inventoryTestConfig(t)
	// Even without provenance, an old authorization cannot route to the ordinary lane.
	raw, _ := json.Marshal(q)
	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["Inventory"].(map[string]any)["NativeOwners"] = []any{map[string]any{"ExpectedSourceAuthorization": "old-authorization"}}
	inventoryTestWrite(t, path, envelope)
	var out, diag bytes.Buffer
	code := applicationFinalizeDispatch([]string{"finalize", path, "sha256:" + strings.Repeat("a", 64)}, bytes.NewReader(nil), &out, &diag)
	if code == 0 || out.Len() != 0 || !strings.Contains(diag.String(), "CONNECTED_INVENTORY_RETIRED") {
		t.Fatalf("authorization retirement: %d %s", code, &diag)
	}
	if _, err := os.Stat(q.Configuration.Store); !os.IsNotExist(err) {
		t.Fatalf("store accessed: %v", err)
	}
}
