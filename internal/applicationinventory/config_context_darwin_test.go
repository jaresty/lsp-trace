package applicationinventory

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/scopejob"
)

// Invocation-local observing context: cancellation is triggered at the actual
// reader boundary, not before the owner starts. No production hook is installed.
type configVerificationContext struct {
	context.Context
	cancel                 context.CancelFunc
	owner                  string
	stream                 bool
	armed, fired, headSeen bool
	streamChecks           int
}

func (c *configVerificationContext) Err() error {
	if err := c.Context.Err(); err != nil {
		return err
	}
	var pcs [64]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	owner, entry, stream := false, false, false
	for {
		f, more := frames.Next()
		if strings.HasSuffix(f.Function, ".headContext") {
			c.headSeen = true
		}
		owner = owner || strings.Contains(f.Function, c.owner)
		entry = entry || strings.HasSuffix(f.Function, ".ReadVerifiedBoundFileCheckedContext")
		stream = stream || strings.Contains(f.Function, ".contextBoundReader.Read")
		if !more {
			break
		}
	}
	if c.armed && owner && ((!c.stream && entry) || (c.stream && stream)) {
		c.streamChecks++
		if !c.stream || c.streamChecks == 2 {
			c.fired = true
			c.cancel()
			return c.Context.Err()
		}
	}
	return nil
}
func newConfigVerificationContext(owner string, stream bool) *configVerificationContext {
	ctx, cancel := context.WithCancel(context.Background())
	return &configVerificationContext{Context: ctx, cancel: cancel, owner: owner, stream: stream, armed: true}
}

func configReadOwnerFixture(t *testing.T) (DurableStore, InventoryJobStatus) {
	t.Helper()
	ec := *enumerationTestConfig(t, 9).Enumeration
	var err error
	ec.Selection, err = scopejob.FreezeSelection([]string{"go"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, vector, _ := is.InventoryRetainedBatchQuoteV1(1)
	c, err := RetainedAcquisitionConfig(ec, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: vector})
	if err != nil {
		t.Fatal(err)
	}
	c, err = OrdinaryEnumerationFunding(c, false, false)
	if err != nil {
		t.Fatal(err)
	}
	c.AcquisitionLimits.FirstFolder = true
	c.AcquisitionLimits.PartitionCursorV2 = true
	c.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
	c, err = BindFolderEnumerationFunding(c, ec.Budget)
	if err != nil {
		t.Fatal(err)
	}
	s := ownedTestStore(t)
	_, ready := enumerationRun(t, s, c)
	return s, ready
}

func TestEnumerationConfigReadCancellationAfterHead(t *testing.T) {
	for _, operation := range []string{"handoff", "status"} {
		for _, stream := range []bool{false, true} {
			name := operation + map[bool]string{false: "-before-config", true: "-during-verification"}[stream]
			t.Run(name, func(t *testing.T) {
				s, ready := configReadOwnerFixture(t)
				_, before, err := s.head(ready.RunID)
				if err != nil {
					t.Fatal(err)
				}
				ctx := newConfigVerificationContext(".ownedConfig", stream)
				defer ctx.cancel()
				if operation == "handoff" {
					_, _, err = s.IndexedFolderOwner(ctx, ready)
				} else {
					_, err = s.JobStatus(ctx, ready.RunID)
				}
				if !ctx.headSeen || !ctx.fired {
					t.Fatalf("config reader bypassed caller context: head=%v fired=%v err=%v", ctx.headSeen, ctx.fired, err)
				}
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("config cancellation lost: %v", err)
				}
				_, after, err := s.head(ready.RunID)
				if err != nil || string(before) != string(after) {
					t.Fatal("cancelled config read changed owner", err)
				}
			})
		}
	}
}

func TestEnumerationCreationCancellationDuringConfigVerification(t *testing.T) {
	s := ownedTestStore(t)
	c := enumerationTestConfig(t, 1)
	ctx := newConfigVerificationContext(".StoreObject", true)
	defer ctx.cancel()
	ctx.armed = false
	j, err := s.createOwned(ctx, c, "", func(stage string) error {
		if stage == "before-config" {
			ctx.armed = true
		}
		return nil
	})
	if !ctx.fired {
		t.Fatalf("creation config verification bypassed caller context: %v", err)
	}
	if !errors.Is(err, context.Canceled) || j.RunID == "" || j.Status != "CREATION_UNCONFIRMED" {
		t.Fatal(j, err)
	}
	h, before, err := s.head(j.RunID)
	if err != nil || h.Phase != "Creating" || h.Status != "CLAIMED" || h.Creation == nil {
		t.Fatal("lost creation claim", h, err)
	}
	if _, err = s.createOwned(context.Background(), c, j.RunID, nil); err == nil {
		t.Fatal("claimed creation replayed")
	}
	_, after, err := s.head(j.RunID)
	if err != nil || string(before) != string(after) {
		t.Fatal("retry rewrote uncertain claim", err)
	}
	observed, err := s.JobStatus(context.Background(), j.RunID)
	if err != nil || observed.Status != "PARTIAL_UNCERTAIN" {
		t.Fatal(observed, err)
	}
}
