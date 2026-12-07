package inventorysuccessor

import (
	"context"
	"encoding/json"
	"lsp-trace/internal/publication"
	"testing"
)

func TestOrdinalAdmissionExactEdges(t *testing.T) {
	// A single prepared page makes the lookup path quote exact, not just an
	// interior upper bound. Refuse before invoking the reader/service callbacks.
	p := struct {
		Run, Plan string
		Members   []PreparedMember
	}{"run", "plan", []PreparedMember{{Size: 19}, {Size: 7}}}
	p.Members[0].File.Path = "a"
	p.Members[1].File.Path = "b"
	b, e := json.Marshal(p)
	if e != nil {
		t.Fatal(e)
	}
	ref := publication.StoredObject{ID: publication.DigestForTest(b)[7:], Bytes: len(b)}
	peak := PrepPeak{Pages: 1, End: 1, Ref: ref}
	if !PricePrepPeak(&peak, nil) {
		t.Fatal("leaf price")
	}
	x := PreparedIndex{Stage: "PREPARED", Plan: StagedNativePlan{Identity: "plan", Ranges: 2, PrepPageBound: 65536}, Cursor: NativePrepCursor{RangePricing: true, Ranges: 2, Pages: 1, Peaks: []PrepPeak{peak}}}
	lookup := 2*uint64(len(b)+1) + 512
	source := uint64(4 * (19 + 1 + 7 + 1))
	service := source + RangeServiceControl(0)
	for _, tc := range []struct {
		name            string
		lookup, service uint64
		reads, calls    int
	}{{"lookup-short", lookup + LookupHeadControl - 1, service, 0, 0}, {"service-short", lookup + LookupHeadControl, service - 1, 1, 0}, {"exact", lookup + LookupHeadControl, service, 1, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			reads, calls := 0, 0
			var q PreparedPeerHead
			claimed, debit, ok := q.LookupClaim(x.Cursor, tc.lookup)
			if ok {
				if !claimed.Valid(2, source) || !claimed.Price.Looking || debit != lookup+LookupHeadControl {
					t.Fatal("lookup charge")
				}
				if _, _, ok := claimed.LookupClaim(x.Cursor, tc.lookup); ok {
					t.Fatal("repeated lookup")
				}
				members, used, e := LookupPreparedOrdinal(context.Background(), func(publication.StoredObject) ([]byte, error) { reads++; return b, nil }, "run", &x, 0, debit-LookupHeadControl)
				if e != nil || used != lookup {
					t.Fatal(e, used)
				}
				var s uint64
				for _, m := range members {
					s += 4 * (uint64(m.Size) + 1)
				}
				next, c, ok := claimed.ServiceClaim(s, tc.service)
				if ok {
					if !next.Valid(2, source) || c != service || next.Debit != debit+c || next.Price.Looking {
						t.Fatal("service charge")
					}
					if _, _, ok := next.ServiceClaim(s, service); ok {
						t.Fatal("repeated service")
					}
					calls++
				} else if next.Debit != 0 || c != 0 || !claimed.Price.Looking || claimed.Debit != debit {
					t.Fatal("shortfall changed spent lookup")
				}
			} else if claimed.Debit != 0 || debit != 0 {
				t.Fatal("short lookup produced grant")
			}
			if reads != tc.reads || calls != tc.calls {
				t.Fatal(reads, calls)
			}
		})
	}
}
func TestPrepPeakBoundaryOverlap(t *testing.T) {
	ref := publication.StoredObject{ID: publication.DigestForTest([]byte("a"))[7:], Bytes: 1}
	p := PrepPeak{Ref: ref, First: 1, End: 6}
	children := []PrepPeak{{First: 1, End: 4, Low: 80, High: 100, Max: 120}, {First: 3, End: 4, Low: 200, High: 200, Max: 200}, {First: 3, End: 6, Low: 300, High: 90, Max: 300}}
	if !PricePrepPeak(&p, children) || p.Low != 516+80 || p.High != 516+90 || p.Max != 516+600 {
		t.Fatal(p)
	}
	children[2].First = 2
	if PricePrepPeak(&p, children) {
		t.Fatal("overlapping interiors")
	}
}
