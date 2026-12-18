//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/publication"
)

// Replaces the historical sizing-prepay oracle. Estimated prices are not
// admission authority; exact acceptance, cancellation and CAS still are.
func TestSemanticClaimIgnoresForecastPricing(t *testing.T) {
	for _, name := range []string{"below-estimate", "zero-estimate", "cancelled", "stale", "unaccepted"} {
		t.Run(name, func(t *testing.T) {
			s, task := recordFixture(t, 2, true)
			ctx := context.Background()
			h, old, e := s.head(task.RunID)
			if e != nil {
				t.Fatal(e)
			}
			h.TaskID = strings.Repeat("d", 64)
			h.Acceptance = "claim-policy-acceptance"
			h.Limit = 1
			if name == "zero-estimate" {
				h.Completion.Stages[0] = 0
			}
			exact, e := s.change(ctx, old, h)
			if e != nil {
				t.Fatal(e)
			}
			if name != "unaccepted" {
				if e = publication.PublishTimedCompletion(ctx, s.Root, h.Acceptance, inventoryAcceptance(h), time.Unix(0, h.AcceptanceDeadline)); e != nil {
					t.Fatal(e)
				}
			}
			use := ctx
			if name == "cancelled" {
				var cancel context.CancelFunc
				use, cancel = context.WithCancel(ctx)
				cancel()
			}
			predecessor := exact
			if name == "stale" {
				predecessor = old
			}
			next, _, allocation, e := s.claimSubmit(use, h, predecessor, 512)
			got, raw, reopen := s.head(task.RunID)
			if reopen != nil {
				t.Fatal(reopen)
			}
			if name == "cancelled" || name == "stale" || name == "unaccepted" {
				if e == nil || !bytes.Equal(raw, exact) || got.Status != "READY" {
					t.Fatal("rejected claim changed READY", e)
				}
				if name == "cancelled" && !errors.Is(e, context.Canceled) {
					t.Fatal("lost cancellation identity", e)
				}
				return
			}
			if e != nil || next.Status != "CLAIMED" || allocation != 0 || got.Used != h.Used || got.Work != h.Work || got.Packets != h.Packets+1 || got.CompletionCursor != h.CompletionCursor+1 || got.DeliverySpent != h.DeliverySpent || got.Delivery.Next != h.Delivery.Next {
				t.Fatal("semantic authority depends on prices or fictional work", e)
			}
			if _, _, _, e = s.claimSubmit(ctx, h, exact, 512); e == nil {
				t.Fatal("exact predecessor replay")
			}
			_, after, e := s.head(task.RunID)
			if e != nil || !bytes.Equal(after, raw) {
				t.Fatal("replay changed committed claim", e)
			}
		})
	}
}
