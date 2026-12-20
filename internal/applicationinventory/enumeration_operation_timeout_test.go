//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

func TestEnumerationCallerContextLifetime(t *testing.T) {
	for _, timed := range []bool{false, true} {
		t.Run(map[bool]string{false: "absent", true: "external"}[timed], func(t *testing.T) {
			s := ownedTestStore(t)
			c := enumerationTestConfig(t, 1)
			ctx := context.Background()
			if timed {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(2*time.Hour))
				defer cancel()
			}
			j, err := s.Create(ctx, c)
			if err != nil {
				t.Fatal(err)
			}
			done, err := s.Enumerate(ctx, j.RunID, j.Head)
			if err != nil || done.Phase != "ReadyForAcquisition" || done.Enumeration.Counts.Selected != 1 {
				t.Fatal(done, err)
			}
			h, _, err := s.head(j.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.inspectEnumeration(ctx, h); err != nil {
				t.Fatal("internal readback expiry", err)
			}
			if _, err = s.Enumerate(ctx, done.RunID, done.Head); err == nil {
				t.Fatal("spent enumeration replayed")
			}
		})
	}
}

func TestEnumerationRejectsFreshOwnerTimeout(t *testing.T) {
	for _, duration := range []time.Duration{-1, 45 * time.Second, 2 * time.Hour} {
		t.Run(duration.String(), func(t *testing.T) {
			s := ownedTestStore(t)
			c := enumerationTestConfig(t, 1)
			c.OperationWindow = duration
			c.Enumeration.Budget.OperationTimeout = duration
			if _, err := s.Create(context.Background(), c); err == nil {
				t.Fatal("obsolete fresh timeout accepted")
			}
			names, err := os.ReadDir(s.Directory)
			if err != nil || len(names) != 0 {
				t.Fatal("rejection had effects", names, err)
			}
		})
	}
}

func TestEnumerationCallerCancellationBoundaries(t *testing.T) {
	for _, when := range []string{"before-create", "before-enumerate", "after-claim"} {
		t.Run(when, func(t *testing.T) {
			s := ownedTestStore(t)
			c := enumerationTestConfig(t, 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if when == "before-create" {
				cancel()
			}
			j, err := s.Create(ctx, c)
			if when == "before-create" {
				if err == nil {
					t.Fatal("cancelled creation admitted")
				}
				names, _ := os.ReadDir(s.Directory)
				if len(names) != 0 {
					t.Fatal("preclaim effects", names)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if when == "before-enumerate" {
				cancel()
			}
			_, err = s.enumerate(ctx, j.RunID, j.Head, func(stage string) error {
				if stage == "after-claim" {
					cancel()
					return context.Canceled
				}
				return nil
			})
			if err == nil {
				t.Fatal("cancelled enumeration admitted")
			}
			got, err := s.JobStatus(context.Background(), j.RunID)
			if err != nil {
				t.Fatal(err)
			}
			if when == "before-enumerate" {
				if got.Head != j.Head || got.Used != j.Used {
					t.Fatal("preclaim modified head")
				}
				return
			}
			if got.Status != "PARTIAL_UNCERTAIN" || got.Enumeration.PendingOperationDeadlineUnixNano != 0 || got.Enumeration.PendingOperationExpired || got.Used <= j.Used {
				t.Fatal(got)
			}
			if _, err = s.Enumerate(context.Background(), got.RunID, got.Head); err == nil {
				t.Fatal("pending claim replayed")
			}
			h, old, err := s.head(j.RunID)
			if err != nil {
				t.Fatal(err)
			}
			h.Deadline = time.Now().Add(time.Hour).UnixNano()
			if _, err = s.change(context.Background(), old, h); err != nil {
				t.Fatal(err)
			}
			if _, err = s.JobStatus(context.Background(), j.RunID); err == nil {
				t.Fatal("invented deadline admitted")
			}
		})
	}
}

// Synthesize historical stored state; do not admit its settings for execution.
func TestEnumerationHistoricalOwnerDeadlineObservation(t *testing.T) {
	s := ownedTestStore(t)
	ctx := context.Background()
	c := enumerationTestConfig(t, 1)
	j, err := s.Create(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.enumerate(ctx, j.RunID, j.Head, func(stage string) error {
		if stage == "after-claim" {
			return errors.New("fixture stop")
		}
		return nil
	})
	if err == nil {
		t.Fatal("fixture did not stop")
	}
	h, old, err := s.head(j.RunID)
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := s.enumerationConfig(ctx, h)
	if err != nil {
		t.Fatal(err)
	}
	oldQuote, err := ownedCreationQuote(h.State.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	frozen.OperationWindow = 30 * time.Second
	frozen.Enumeration.Budget.OperationTimeout = frozen.OperationWindow
	raw, err := json.Marshal(frozen)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := publication.StoreObject(s.Root, "inventory-owned-config-", raw)
	if err != nil {
		t.Fatal(err)
	}
	newQuote, err := ownedCreationQuote(len(raw))
	if err != nil {
		t.Fatal(err)
	}
	h.State, h.Enumeration.Config = ref, ref
	h.Used = h.Used - oldQuote + newQuote
	h.Work = h.Used * 32
	h.Issued = time.Now().Add(-2 * time.Minute).UnixNano()
	h.Deadline = time.Now().Add(-time.Minute).UnixNano()
	if _, err = s.change(ctx, old, h); err != nil {
		t.Fatal(err)
	}
	_, before, err := s.head(j.RunID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.JobStatus(ctx, j.RunID)
	if err != nil || got.Enumeration == nil || got.Enumeration.PendingOperationDeadlineUnixNano != h.Deadline || !got.Enumeration.PendingOperationExpired {
		t.Fatal(got, err)
	}
	_, after, err := s.head(j.RunID)
	if err != nil || string(before) != string(after) {
		t.Fatal("historical head rewritten", err)
	}
	if _, err = s.Enumerate(ctx, got.RunID, got.Head); err == nil {
		t.Fatal("historical spent operation resumed")
	}
}

func TestEnumerationCreationClaimNoProductDeadline(t *testing.T) {
	for _, timed := range []bool{false, true} {
		s := ownedTestStore(t)
		c := enumerationTestConfig(t, 1)
		ctx := context.Background()
		if timed {
			var cancel context.CancelFunc
			ctx, cancel = context.WithDeadline(ctx, time.Now().Add(2*time.Hour))
			defer cancel()
		}
		stop := errors.New("retained creation claim")
		j, err := s.createOwned(ctx, c, "", func(stage string) error {
			if stage == "after-claim" {
				return stop
			}
			return nil
		})
		if !errors.Is(err, stop) {
			t.Fatal(err)
		}
		h, _, err := s.head(j.RunID)
		if err != nil || h.Deadline != 0 || h.Status != "CLAIMED" {
			t.Fatal(h, err)
		}
	}
}
