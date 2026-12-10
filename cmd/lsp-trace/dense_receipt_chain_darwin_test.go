//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
)

// Read-only witness: never invokes the owner or resumes a retained run.
func TestDenseRetainedReceiptChain(t *testing.T) {
	path := os.Getenv("CENSUS_TEST_DENSE_RETAINED_OWNER")
	if path == "" {
		t.Skip("requires a retained dense terminal owner")
	}
	b, err := os.ReadFile(path)
	var owner struct {
		Content struct{ TerminalReceipt publication.StoredObject }
	}
	if err != nil || json.Unmarshal(b, &owner) != nil || !owner.Content.TerminalReceipt.Valid() {
		t.Fatal("invalid retained terminal owner", err)
	}
	base := filepath.Base(path)
	run := strings.TrimSuffix(strings.TrimPrefix(base, "inventory-run-"), ".json")
	verifyDenseReceiptChain(t, filepath.Dir(path), run, owner.Content.TerminalReceipt, denseProfile().ranges)
}

// Field order is the wire order used for the inline receipt commitment.
type denseReceiptWire struct {
	InlineEmpty                                    bool `json:",omitempty"`
	Run, Plan, Observation, Members                string
	Ordinal                                        int
	ByteLimit, PacketLimit, Before, Used, Forecast uint64
	OwnerDeadline                                  int64
	Status                                         string
	Previous, Receipt                              publication.StoredObject
	Deadline                                       int64
	Slots                                          []struct {
		Lead, Unavailable string
		Source            publication.StoredObject
	}
}

func verifyDenseReceiptChain(t *testing.T, store, run string, terminal publication.StoredObject, counts [4]int) {
	t.Helper()
	durable := filepath.Join(store, "durable")
	check := func(b []byte, ref publication.StoredObject) {
		t.Helper()
		if !ref.Valid() || ref.Bytes != len(b) || ref.ID != fmt.Sprintf("%x", sha256.Sum256(b)) {
			t.Fatalf("invalid dense object %v, bytes=%d", ref, len(b))
		}
	}
	read := func(path string) []byte {
		t.Helper()
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	object := func(dir, prefix string, ref publication.StoredObject) []byte {
		t.Helper()
		if !ref.Valid() {
			t.Fatalf("invalid %s reference: %v", prefix, ref)
		}
		b := read(filepath.Join(dir, prefix+ref.ID+".json"))
		check(b, ref)
		return b
	}
	next := terminal
	var successor *is.CapturedRangePrefix
	for ord := len(counts) - 1; ord >= 0; ord-- {
		var p is.CapturedRangePrefix
		if json.Unmarshal(object(store, "folder-prefix-", next), &p) != nil || p.Ordinal != ord || successor != nil && successor.Before != p.Captured {
			t.Fatalf("broken dense prefix at %d", ord)
		}
		var c denseReceiptWire
		if json.Unmarshal(read(filepath.Join(durable, fmt.Sprintf("folder-range-%s-%06d", run, ord))), &c) != nil || c.Run != run || c.Ordinal != ord || c.Status != "CAPTURED" || c.Slots != nil || c.Receipt != p.Captured.Ref || c.Before != p.Before.Used || c.Used != p.Captured.Used || c.Used <= c.Before || c.Previous != p.Before.Ref || c.Observation != p.Captured.Observation || c.Members != p.Captured.Members || c.InlineEmpty != p.Captured.InlineEmpty || c.InlineEmpty != (counts[ord] == 0) {
			t.Fatalf("dense capture/receipt mismatch at %d", ord)
		}
		ref := c.Receipt
		c.Receipt = publication.StoredObject{}
		if c.InlineEmpty {
			if c.Members != fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("null"))) {
				t.Fatalf("nonempty membership at %d", ord)
			}
			c.Status = "EMPTY_RECEIPT"
		} else {
			c.Status = "CLAIMED"
			var r denseReceiptWire
			if json.Unmarshal(object(durable, "folder-range-receipt-", ref), &r) != nil || len(r.Slots) != counts[ord] {
				t.Fatalf("wrong dense slots at %d", ord)
			}
			c.Slots = r.Slots
			for i, s := range r.Slots {
				target := fmt.Sprintf("target-%06d", i)
				if i == 0 {
					target = "root"
				}
				if s.Lead != is.PartitionLeadID(ord, target) || s.Unavailable != "" {
					t.Fatalf("wrong dense slot at %d/%d: %+v", ord, i, s)
				}
				object(durable, "inventory-preparation-source-", s.Source)
			}
		}
		preimage, e := json.Marshal(c)
		if e != nil {
			t.Fatal(e)
		}
		check(preimage, ref)
		next = p.Previous
		successor = &p
	}
	if next != (publication.StoredObject{}) || successor.Before != (is.RangeCapture{}) {
		t.Fatal("dense receipt chain did not end at origin")
	}
}
