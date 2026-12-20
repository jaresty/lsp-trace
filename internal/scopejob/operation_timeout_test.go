package scopejob

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnumerationCallerContextNoInternalDeadline(t *testing.T) {
	c, root, _ := fixture(t)
	if c.Budget.OperationTimeout != 0 {
		t.Fatal("product timeout default remains")
	}
	file(t, c.Workspace, "a.go")
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r, err := Start(context.Background(), root, c, Hooks{Now: func() time.Time { return now }, AfterClaim: func(uint64) error { now = now.Add(2 * time.Hour); return nil }})
	if err != nil || r.State != "SCOPE_READY" || r.Counts.Selected != 1 {
		t.Fatalf("elapsed enumeration: state=%s reason=%s err=%v", r.State, r.Reason, err)
	}
	again, err := InspectContext(context.Background(), root, r.JobID, now)
	if err != nil || again.Spent != r.Spent || again.Expired {
		t.Fatalf("elapsed readback: %+v %v", again, err)
	}
}

func TestEnumerationRejectsFreshProductTimeouts(t *testing.T) {
	for _, choice := range []string{"negative", "positive", "job"} {
		t.Run(choice, func(t *testing.T) {
			c, root, store := fixture(t)
			switch choice {
			case "negative":
				c.Budget.OperationTimeout = -1
			case "positive":
				c.Budget.OperationTimeout = 45 * time.Second
			case "job":
				d := time.Now().Add(time.Hour)
				c.JobDeadline = &d
			}
			if cursor, err := OpenEnumeration(c); !errors.Is(err, ErrInvalid) {
				if cursor != nil {
					cursor.Close()
				}
				t.Fatalf("obsolete cursor timeout accepted: %v", err)
			}
			if _, err := Start(context.Background(), root, c, Hooks{}); !errors.Is(err, ErrInvalid) {
				t.Fatalf("obsolete fresh choice accepted: %v", err)
			}
			names, err := os.ReadDir(store)
			if err != nil || len(names) != 0 {
				t.Fatal("rejection had effects", names, err)
			}
		})
	}
}

func TestEnumerationCallerCancellationAndPending(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			c, root, store := fixture(t)
			ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(2*time.Hour))
			defer cancel()
			if when == "before" {
				cancel()
			}
			r, err := Start(ctx, root, c, Hooks{AfterClaim: func(uint64) error { cancel(); return errors.New("interrupted after claim") }})
			if when == "before" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				names, e := os.ReadDir(store)
				if e != nil || len(names) != 0 {
					t.Fatal("cancelled preclaim had effects", names, e)
				}
				return
			}
			if err == nil {
				t.Fatal("lost interruption")
			}
			got, err := Inspect(root, r.JobID, time.Now().Add(24*time.Hour))
			if err != nil || !got.PendingClaim || got.PendingOperationDeadline != nil || got.PendingOperationExpired || got.Spent.Steps == 0 {
				t.Fatal(got, err)
			}
			var q claim
			if _, err = getContext(context.Background(), root, filename(r.JobID, "claim", 0), &q, ClaimBytes); err != nil {
				t.Fatal(err)
			}
			q.OperationDeadline = time.Now().Add(time.Hour)
			raw, _ := seal(q)
			if err = os.WriteFile(filepath.Join(store, filename(r.JobID, "claim", 0)), raw, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = Inspect(root, r.JobID, time.Now()); !errors.Is(err, ErrIntegrity) {
				t.Fatal("invented stored deadline admitted", err)
			}
		})
	}
}

// Construct a historical artifact, not a newly executable positive-timeout job.
func TestEnumerationHistoricalDeadlineObservation(t *testing.T) {
	c, root, store := fixture(t)
	c.Budget.OperationTimeout = time.Nanosecond
	c, err := Canonical(c)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Hour)
	id := "v2-00000000000000000000000000000012"
	child, err := root.OpenPrivateChild("scope-"+id, true)
	if err != nil {
		t.Fatal(err)
	}
	child.Close()
	config, _ := json.Marshal(c)
	h := Head{Schema: Schema, ID: id, Config: c, ConfigDigest: digest(config), Started: now, WorkModel: "policy-v2"}
	raw, err := put(root, prefix(id)+"head.json", h, HeadBytes-NamespaceBytes)
	if err != nil {
		t.Fatal(err)
	}
	spent, ok := quote(h, initialSpent(h), BatchSteps)
	if !ok {
		t.Fatal("fixture quote")
	}
	q := claim{0, digest(raw), spent, BatchSteps, SegmentBytes, c.Roots, now, now.Add(c.Budget.OperationTimeout)}
	if _, err = put(root, filename(id, "claim", 0), q, ClaimBytes); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(store, filename(id, "claim", 0)))
	got, err := InspectContext(context.Background(), root, id, time.Now())
	if err != nil || !got.PendingClaim || !got.PendingOperationExpired || got.PendingOperationDeadline == nil || !got.PendingOperationDeadline.Equal(q.OperationDeadline) {
		t.Fatal(got, err)
	}
	after, _ := os.ReadFile(filepath.Join(store, filename(id, "claim", 0)))
	if string(before) != string(after) {
		t.Fatal("readback rewrote history")
	}
}
