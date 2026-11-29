//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Test-only entry: existing history meter's controlled clock, after original
// leases, with a distinct processing horizon. This creates no processing/native
// token; the external fixture separately exercises real funded inspection CAS.
func RetainedLinuxExpiredHistoryForTest(t *testing.T, root *publication.Root, run string) {
	t.Helper()
	ctx := context.Background()
	raw, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, "inventory-run-"+run+".json", 16384)
	if e != nil {
		t.Fatal(e)
	}
	h, f, e := inventoryParentDecodeV1(raw)
	if e != nil {
		t.Fatal(e)
	}
	cr, e := publication.ReadObject(root, "inventory-owned-config-", h.State)
	if e != nil {
		t.Fatal(e)
	}
	var c retainedConfigV1
	if json.Unmarshal(cr, &c) != nil {
		t.Fatal("config")
	}
	a, e := retainedProgressContextV1(ctx, f)
	if e != nil {
		t.Fatal(e)
	}
	members, e := retainedEnumerationMembersV1(ctx, root, run, raw)
	if e != nil {
		t.Fatal(e)
	}
	at := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(ctx, at.Add(time.Second))
	defer cancel()
	capture := &retainedInspectionCaptureV1{now: func() time.Time { return at }}
	if e = verifyRetainedHistoryV1(ctx, root, raw, c, members, capture); e != nil || !capture.found || a.Retained != 2 || len(capture.data.Artifacts) == 0 {
		t.Fatal("expired historical readback", e)
	}
}

// Forge genuinely committed inspection claims, never receipts or provider
// results. Independent issuer must reject before child namespace creation.
func RetainedLinuxHostileFreshInspectionForTest(t *testing.T, root *publication.Root, directory, run, variant string) {
	t.Helper()
	ctx := context.Background()
	selector := "inventory-run-" + run + ".json"
	original, e := publication.ReadVerifiedBoundFileCheckedContext(ctx, root, selector, 16384)
	if e != nil {
		t.Fatal(e)
	}
	h, f, e := inventoryParentDecodeV1(original)
	if e != nil {
		t.Fatal(e)
	}
	a, e := retainedProgressContextV1(ctx, f)
	if e != nil {
		t.Fatal(e)
	}
	if variant == "absolute-linux" {
		h.Linux.NativeH++
		h.Used++
		h.Work += 32
		retainedSetContextV1(ctx, f, "Linux", h.Linux)
		retainedSetContextV1(ctx, f, "Used", h.Used)
		retainedSetContextV1(ctx, f, "Work", h.Work)
	} else if variant == "config" {
		raw, e := publication.ReadObject(root, "inventory-owned-config-", h.State)
		if e != nil {
			t.Fatal(e)
		}
		var c retainedConfigV1
		if json.Unmarshal(raw, &c) != nil {
			t.Fatal("config")
		}
		c.LinuxPolicy.Target = "linux/arm64"
		body, _ := json.Marshal(c)
		ref, e := publication.StoreObject(root, "inventory-owned-config-", body)
		if e != nil {
			t.Fatal(e)
		}
		h.State = ref
		retainedSetContextV1(ctx, f, "State", ref)
	} else {
		raw, e := publication.ReadObject(root, "inventory-retained-batch-", a.Prefix)
		if e != nil {
			t.Fatal(e)
		}
		var r InventoryRetainedRecordV1
		if json.Unmarshal(raw, &r) != nil {
			t.Fatal("record")
		}
		switch variant {
		case "profile":
			claim, cf, e := inventoryParentDecodeV1(r.Evidence.ReservationClaim)
			if e != nil {
				t.Fatal(e)
			}
			claim.Native.Profile.Schema = "forged"
			retainedSetContextV1(ctx, cf, "Native", claim.Native)
			r.Evidence.ReservationClaim, e = linuxVerificationEnvelopeV1(cf)
			if e != nil {
				t.Fatal(e)
			}
			r.Evidence.ParentHead = cat.NativeDigestV3(r.Evidence.ReservationClaim)
		case "source-policy":
			claim, cf, e := inventoryParentDecodeV1(r.Evidence.LinuxPreparation.Claimed)
			if e != nil {
				t.Fatal(e)
			}
			claim.Linux.Preparation.ConfigID = strings.Repeat("f", 64)
			retainedSetContextV1(ctx, cf, "Linux", claim.Linux)
			r.Evidence.LinuxPreparation.Claimed, e = linuxVerificationEnvelopeV1(cf)
			if e != nil {
				t.Fatal(e)
			}
		default:
			t.Fatal("unknown adversary", variant)
		}
		body, _ := json.Marshal(r)
		ref, e := publication.StoreObject(root, "inventory-retained-batch-", body)
		if e != nil {
			t.Fatal(e)
		}
		a.HistoryBytes = a.HistoryBytes - uint64(a.Prefix.Bytes) + uint64(ref.Bytes)
		a.Prefix = ref
		retainedSetContextV1(ctx, f, "Acquisition", a)
	}
	before, e := linuxVerificationEnvelopeV1(f)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = publication.CommitBoundFile(ctx, root, selector, original, before); e != nil {
		t.Fatal("adversary CAS", e)
	}
	q, v, ok := InventoryRetainedInspectionQuoteV1(a.Retained+a.Inspections, a.HistoryBytes, a.HistoryObjects)
	if !ok {
		t.Fatal("inspection quote")
	}
	end := time.Now().Add(10 * time.Second)
	nonce := strings.Repeat("a", 64)
	a.Inspection = &InventoryRetainedInspectionClaimV1{ParentHead: cat.NativeDigestV3(before), Nonce: nonce, Prefix: a.Prefix, Deadline: end.UnixNano()}
	a.HistoryH += q
	for i, n := range v {
		a.Charged[i] += n
		a.HistoryVector[i] += n
	}
	retainedSetContextV1(ctx, f, "Acquisition", a)
	retainedSetContextV1(ctx, f, "Status", "INSPECTING")
	retainedSetContextV1(ctx, f, "TaskID", nonce)
	retainedSetContextV1(ctx, f, "Deadline", end.UnixNano())
	retainedSetContextV1(ctx, f, "Used", h.Used+q)
	retainedSetContextV1(ctx, f, "Work", (h.Used+q)*32)
	retainedSetContextV1(ctx, f, "Packets", h.Packets+1)
	after, e := linuxVerificationEnvelopeV1(f)
	if e != nil {
		t.Fatal(e)
	}
	proof, e := publication.CommitBoundFile(ctx, root, selector, before, after)
	if e != nil {
		t.Fatal("fresh inspection CAS", e)
	}
	names := func() []string {
		entries, e := os.ReadDir(directory)
		if e != nil {
			t.Fatal(e)
		}
		var out []string
		for _, entry := range entries {
			out = append(out, entry.Name())
		}
		return out
	}
	initial := names()
	if _, e = VerifyRetainedInspectionFromCommitV1(ctx, proof); e == nil {
		t.Fatal("hostile history accepted", variant)
	}
	if !reflect.DeepEqual(initial, names()) {
		t.Fatal("verifier created namespace before history rejection")
	}
}
