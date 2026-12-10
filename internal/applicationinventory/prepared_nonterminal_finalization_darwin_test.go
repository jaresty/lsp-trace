package applicationinventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
)

func TestPreparedNonterminalFinalizationContext(t *testing.T) {
	for _, name := range []string{"fresh_timer_expired", "caller_canceled", "explicit_finite_expired", "legacy_finite_expired", "unmarked_operation_expired"} {
		t.Run(name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "prepared-finalization-fixture-")
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("scratch fixture: %s", dir)
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			root, err := publication.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			durable, err := root.OpenPrivateChild("durable", true)
			if err != nil {
				t.Fatal(err)
			}
			defer durable.Close()
			setup := context.Background()
			start := time.Now()
			const window = 700 * time.Millisecond
			deadline := start.Add(window)
			caller, cancelCaller := context.WithTimeout(setup, 5*time.Second)
			defer cancelCaller()
			run := strings.Repeat("a", 64)
			ref := publication.StoredObject{ID: strings.Repeat("b", 64), Bytes: 1}
			policy := scopejob.InventoryReadbackFunding
			reserve := uint64(scopejob.ReadbackBytesPerClaim)
			enumeration := &ownedEnumeration{Policy: policy, Config: ref, Claims: 1, Batches: 1, MetadataBytes: 1, Last: ref.ID, Closed: true, ReadbackReserved: reserve}
			used, err := ownedCreationQuote(ref.Bytes)
			if err != nil {
				t.Fatal(err)
			}
			used += enumerationFixed + scopejob.InventoryBatchBytes(policy)
			prior := durableInventoryHead{Schema: retainedAcquisitionHeadVersion, RunID: run, Phase: "ReadyForAcquisition", Status: "READY", State: ref, Issued: 1, Used: used, Work: 32 * used, Packets: 4, Limit: 1 << 30, Enumeration: enumeration}
			if !retainedAcquisitionHeadValid(prior) {
				t.Fatal("invalid synthetic ready predecessor")
			}
			priorBytes, err := encodeInventoryHead(prior)
			if err != nil {
				t.Fatal(err)
			}
			h := prior
			h.Phase, h.Status, h.TaskID = "FirstFolderPartitionsV2", "CLAIMED", cat.NativeDigestV3(priorBytes)[7:]
			h.Packets++
			h.FolderIndexBytes = 1
			h.IndexWindows = &is.IntegrityWindowPlan{Count: 1, Peak: 1}
			debit, ok := is.IndexedOwnerDebit(policy, 1, reserve, 1)
			debit, ok = h.IndexWindows.AddPageDebit(debit, ok)
			if !ok {
				t.Fatal("invalid synthetic indexed owner charge")
			}
			ranges := is.PreparedRouteThreshold() + 1
			const bound = 4096
			h.NativePrep = &nativePrepHead{Options: []byte(`{"CompletionByteLimit":65536,"CompletionPacketLimit":8}`), Plan: is.StagedNativePlan{Identity: "fixture-plan", Root: ref, Ranges: ranges, Members: ranges, Regular: ranges, PrepPageBound: bound}, Cursor: is.NativePrepCursor{Rows: ranges, Members: ranges, Pages: 1, Ranges: ranges, RangeMembers: 1, Tail: ref, Last: "fixture-last", Peaks: []is.PrepPeak{{Ref: ref, Pages: 1, End: ranges}}}, Deadline: deadline.UnixNano(), Debit: prepHeadCharge + prepFixed(ref.Bytes, bound), Stage: "PREPARED"}
			x := h.NativePrep
			cfg := OwnedInventoryConfig{Schema: retainedAcquisitionConfigVersion, ResourcePolicy: policy, AcquisitionLifetime: new(uint64)}
			switch name {
			case "fresh_timer_expired", "caller_canceled", "unmarked_operation_expired":
				x.Deadline, x.OperationOnly = 0, true
				x.InitialClaimDeadline, x.OperationWindow = deadline.UnixNano(), window
				cfg.PreparedOperationOnly = true
				if name != "unmarked_operation_expired" {
					x.CallerBoundFinalization = freshOrdinaryCallerBoundFinalization(cfg, time.Time{})
					if !x.CallerBoundFinalization {
						t.Fatal("fresh ordinary policy not selected")
					}
				}
			case "explicit_finite_expired":
				x.InitialClaimDeadline, x.OperationWindow = deadline.UnixNano(), 2*window
				if freshOrdinaryCallerBoundFinalization(cfg, deadline) {
					t.Fatal("finite configuration selected fresh policy")
				}
			}
			if name == "legacy_finite_expired" {
				h.PreparedPeer = &is.PreparedPeerHead{Spent: true, Debit: is.PreparedPeerCost(0, 0)}
			} else {
				x.Cursor.RangePricing = true
				x.Cursor.Peaks[0].Low, x.Cursor.Peaks[0].High, x.Cursor.Peaks[0].Max = 1, 1, 1
				x.Plan.SourceDebit, x.Cursor.SourceSpend = 1, 1
				x.Debit++
				q, _, ok := (is.PreparedPeerHead{}).LookupClaim(x.Cursor, h.Limit)
				if !ok {
					t.Fatal("synthetic lookup quote refused")
				}
				q, _, ok = q.ServiceClaim(1, h.Limit)
				if !ok {
					t.Fatal("synthetic service quote refused")
				}
				h.PreparedPeer = &q
			}
			cut := x.operationEnd(caller, start)
			ctx, cancel := context.WithDeadline(caller, cut)
			defer cancel()
			h.Used += debit + h.NativePrep.Debit + h.PreparedPeer.Debit
			h.Work = 32 * h.Used
			if !retainedAcquisitionHeadValid(h) {
				t.Fatal("invalid synthetic spent owner")
			}
			before, err := encodeInventoryHead(h)
			if err != nil {
				t.Fatal(err)
			}
			ownerName := inventoryHeadName(run)
			seed := func(r *publication.Root, name string, raw []byte) {
				t.Helper()
				if _, e := publication.PublishBoundFile(r, name, raw, func(got []byte) error {
					if !bytes.Equal(got, raw) {
						return fmt.Errorf("fixture %s differs from its preimage", name)
					}
					return nil
				}); e != nil {
					t.Fatal(e)
				}
			}
			seed(root, ownerName, before)

			// Reconstruct the actual inline-empty receipt format without claiming or
			// running service work. Real restore verifies both the hash and bound file.
			manifest := FrozenRangeManifest{Deadline: h.NativePrep.Deadline, ByteLimit: 65536, PacketLimit: 8}
			manifest.Snapshot.Run, manifest.Snapshot.Plan.Identity = run, h.NativePrep.Plan.Identity
			rec := rangeReceipt{InlineEmpty: true, Run: run, Plan: h.NativePrep.Plan.Identity, Observation: "fixture-observation", Members: cat.NativeDigestV3([]byte("null")), Status: "EMPTY_RECEIPT", Used: 32768, ByteLimit: manifest.ByteLimit, PacketLimit: manifest.PacketLimit, Deadline: manifest.Deadline, OwnerDeadline: cut.UnixNano()}
			marshal := func(v any) []byte {
				t.Helper()
				b, e := json.Marshal(v)
				if e != nil {
					t.Fatal(e)
				}
				return b
			}
			receipt := marshal(rec)
			rec.Receipt = publication.StoredObject{ID: cat.NativeDigestV3(receipt)[7:], Bytes: len(receipt)}
			rec.Status = "CAPTURED"
			next := is.CapturedRangePrefix{Observation: rec.Observation, Captured: is.RangeCapture{InlineEmpty: true, Ref: rec.Receipt, Used: rec.Used, Observation: rec.Observation, Members: rec.Members}}
			seed(durable, fmt.Sprintf("folder-range-%s-%06d", run, 0), marshal(rec))
			if _, err = restoreRangeCapture(ctx, durable, manifest, next); err != nil || ctx.Err() != nil {
				t.Fatalf("restore authenticated fixture before cutoff: %v / %v", err, ctx.Err())
			}
			if name == "caller_canceled" {
				cancelCaller()
			}
			<-ctx.Done()
			if name == "caller_canceled" {
				if caller.Err() != context.Canceled || ctx.Err() != context.Canceled {
					t.Fatal("caller cancellation not observed")
				}
			} else if caller.Err() != nil || ctx.Err() != context.DeadlineExceeded {
				t.Fatalf("expected operation deadline alone to expire: caller=%v operation=%v", caller.Err(), ctx.Err())
			}
			t.Logf("capture verified before operation stopped: caller=%v operation=%v", caller.Err(), ctx.Err())
			o := &PreparedOrdinal{store: DurableStore{Root: root}, h: h, after: before, caller: caller, end: cut}
			digest, ready, err := o.finalizeNonterminal(ctx, next)
			readOwner := func() []byte {
				t.Helper()
				b, e := publication.ReadVerifiedBoundFileChecked(root, ownerName, int64(inventoryHeadLimit(h)))
				if e != nil {
					t.Fatal(e)
				}
				return b
			}
			after := readOwner()
			prefixBytes := marshal(next)
			prefixRef := publication.StoredObject{ID: cat.NativeDigestV3(prefixBytes)[7:], Bytes: len(prefixBytes)}
			if name != "fresh_timer_expired" {
				if err != ErrDurableInventory || digest != "" || ready || !bytes.Equal(after, before) {
					t.Fatalf("expired exact owner changed or finalization admitted: %v %q %t", err, digest, ready)
				}
				if files, e := filepath.Glob(filepath.Join(dir, "folder-prefix-*")); e != nil || len(files) != 0 {
					t.Fatalf("expired context published a prefix: %v %v", files, e)
				}
				t.Log("refused with exact original owner bytes and no prefix")
				return
			}
			expected := h
			v := *h.PreparedPeer
			v.Spent, v.Next, v.Prefix = false, 1, prefixRef
			expected.PreparedPeer = &v
			want, e := encodeInventoryHead(expected)
			if e != nil {
				t.Fatal(e)
			}
			if err != nil || digest != cat.NativeDigestV3(want) || !ready || !bytes.Equal(after, want) {
				t.Fatalf("live exact owner did not advance once: %v %q %t", err, digest, ready)
			}
			if got, e := publication.ReadObject(root, "folder-prefix-", prefixRef); e != nil || !bytes.Equal(got, prefixBytes) {
				t.Fatalf("live prefix invalid: %v", e)
			}
			if _, _, e := o.finalizeNonterminal(ctx, next); e == nil || !bytes.Equal(readOwner(), want) {
				t.Fatalf("replayed exact predecessor admitted: %v", e)
			}
			t.Logf("exact owner advanced once; unchanged charge used=%d work=%d debit=%d; exact replay refused", h.Used, h.Work, h.PreparedPeer.Debit)
		})
	}
}
