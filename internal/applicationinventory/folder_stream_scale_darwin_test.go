package applicationinventory

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"lsp-trace/internal/censusacquisition"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Kill a distinct process after the durable READY->CLAIMED CAS. Reopening the
// store in this process must not recover the live proof or mint another one.
func TestKilledFolderStreamClaim(t *testing.T) {
	if testing.Short() {
		t.Skip("large fixture")
	}
	d := t.TempDir()
	marker := filepath.Join(d, "marker")
	cmd := exec.Command(os.Args[0], "-test.run=^TestOrdinaryFolderStreamScale$/^kill-child$")
	cmd.Env = append(os.Environ(), "TMPDIR="+d, "LSP_TRACE_TEST_KILL_MARKER="+marker)
	out, e := cmd.CombinedOutput()
	exit, ok := e.(*exec.ExitError)
	if !ok || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("kill: %v %s", e, out)
	}
	b, e := os.ReadFile(marker)
	if e != nil {
		t.Fatal(e)
	}
	var state []string
	if json.Unmarshal(b, &state) != nil || len(state) != 3 {
		t.Fatal("invalid marker")
	}
	root, e := publication.OpenRoot(state[0])
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	s := DurableStore{Root: root, Directory: state[0]}
	h, _, e := s.head(state[1])
	if e != nil || h.Status != "CLAIMED" || h.Phase != "FirstFolderPartitionsV2" || h.IndexWindows == nil || h.IndexWindows.OrderedReadback == 0 {
		t.Fatal("lost debit", e)
	}
	ctx := context.Background()
	if _, _, e = s.FirstFolderPartitionOwnerV2(ctx, state[1], state[2]); e == nil {
		t.Fatal("replayed killed owner")
	}
	if _, _, e = s.IndexedFolderOwner(ctx, InventoryJobStatus{RunID: state[1], Head: state[2]}); e == nil {
		t.Fatal("reconstituted live index")
	}
}

func TestOrdinaryFolderStreamScale(t *testing.T) {
	if testing.Short() {
		t.Skip("large filesystem fixture")
	}
	ctx := context.Background()
	ec := *enumerationTestConfig(t, 0).Enumeration
	ws := ec.Workspace
	for i := 0; i < 105000; i++ {
		d := filepath.Join(ws, fmt.Sprintf("d%04d", i/256))
		if i%256 == 0 {
			if e := os.Mkdir(d, 0700); e != nil {
				t.Fatal(e)
			}
		}
		if e := os.WriteFile(filepath.Join(d, fmt.Sprintf("m%06d.go", i)), nil, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example\n"), 0600); e != nil {
		t.Fatal(e)
	}
	// Oracle traverses native directory order directly, not cursor batches, the
	// encoder, any retained segment, or the verifier's membership projection.
	var oracle []scopejob.Record
	var walk func(string)
	walk = func(rel string) {
		d, e := os.Open(filepath.Join(ws, rel))
		if e != nil {
			t.Fatal(e)
		}
		list, e := d.ReadDir(-1)
		if err := d.Close(); err != nil || e != nil {
			t.Fatal(e, err)
		}
		for _, de := range list {
			p := filepath.Join(rel, de.Name())
			if de.IsDir() {
				walk(p)
				continue
			}
			info, e := os.Lstat(filepath.Join(ws, p))
			if e != nil {
				t.Fatal(e)
			}
			r := scopejob.Record{Path: p, Kind: "REGULAR_FILE", Role: "SUPPORTED_UNACQUIRED", LanguageID: "go", Size: info.Size(), Mode: uint32(info.Mode()), ModifiedNS: info.ModTime().UnixNano(), MetadataObserved: true}
			if p == "go.mod" {
				r.Role = "NOT_SOURCE"
				r.LanguageID = ""
			}
			oracle = append(oracle, r)
		}
	}
	walk("")
	if len(oracle) != 105001 {
		t.Fatal(len(oracle))
	}
	den := sha256.Sum256([]byte("lsp-trace.ordered-regular-records.v1"))
	for j := len(oracle) - 1; j >= 0; j-- {
		b, e := json.Marshal(oracle[j])
		if e != nil {
			t.Fatal(e)
		}
		buf := binary.BigEndian.AppendUint64(nil, uint64(len(b)))
		buf = append(buf, b...)
		buf = append(buf, den[:]...)
		den = sha256.Sum256(buf)
	}
	ec.Selection, _ = scopejob.FreezeSelection([]string{"go"}, nil)
	_, v, _ := is.InventoryRetainedBatchQuoteV1(1)
	c, e := RetainedAcquisitionConfig(ec, 64<<20, InventoryAcquisitionLimits{MaxOperations: 1, MaxQueriesPerOperation: 1, Vector: v})
	if e != nil {
		t.Fatal(e)
	}
	c, e = OrdinaryEnumerationFunding(c, false, false)
	if e != nil {
		t.Fatal(e)
	}
	c.EnumerationRequireGoRoot = true
	c.AcquisitionLimits.DefaultUnit = is.InventoryFirstUnitV1
	c.AcquisitionLimits.FirstFolder = true
	c.AcquisitionLimits.PartitionCursorV2 = true
	c, e = BindFolderEnumerationFunding(c, scopejob.DefaultBudget())
	if e != nil {
		t.Fatal(e)
	}
	for _, arm := range []string{"intact", "corrupt-early", "corrupt-late", "swap-early", "swap-late", "remove-early", "remove-late", "cancel", "expired", "kill-child"} {
		t.Run(arm, func(t *testing.T) {
			marker := os.Getenv("LSP_TRACE_TEST_KILL_MARKER")
			if arm == "kill-child" && marker == "" {
				t.Skip("driven by TestKilledFolderStreamClaim")
			}
			s := ownedTestStore(t)
			start := time.Now()
			_, ready := enumerationRun(t, s, c)
			if !ready.Enumeration.Closed {
				t.Fatal(ready.Enumeration)
			}
			p, proof, e := s.IndexedFolderOwner(ctx, ready)
			if e != nil {
				t.Fatal(e)
			}
			claimCtx, cancel := context.WithTimeout(ctx, c.OperationWindow)
			defer cancel()
			attempt := func() error {
				_, err := p.Execute(claimCtx, proof, func(int, []sessionruntime.PrivateDiscoveryMember) (sessionruntime.PrivateDiscoveryConstruction, error) {
					panic("unexpected provider")
				}, func([]censusacquisition.SourceFile, func(string, lsp.Position) error) func(context.Context, *sessionruntime.PrivateDiscoverySession) error {
					panic("unexpected discovery")
				}, func(context.Context, int, string, string, string, sessionruntime.PrivateDiscoveryOwnedMethods) (is.RangeCapture, error) {
					panic("unexpected transfer")
				})
				return err
			}
			head, _, err := s.head(ready.RunID)
			if err != nil {
				t.Fatal(err)
			}
			ordinal := 0
			if strings.HasSuffix(arm, "late") {
				ordinal = head.Enumeration.Batches - 2
			}
			name := filepath.Join(s.Directory, enumerationName(ready.RunID, ordinal))
			switch {
			case strings.HasPrefix(arm, "corrupt"):
				f, err := os.OpenFile(name, os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteAt([]byte{'!'}, 0)
				ce := f.Close()
				if err != nil || ce != nil {
					t.Fatal(err, ce)
				}
			case strings.HasPrefix(arm, "remove"):
				if e = os.Remove(name); e != nil {
					t.Fatal(e)
				}
			case strings.HasPrefix(arm, "swap"):
				other := filepath.Join(s.Directory, enumerationName(ready.RunID, ordinal+1))
				if err := os.Rename(name, name+".swap"); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(other, name); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(name+".swap", other); err != nil {
					t.Fatal(err)
				}
			case arm == "kill-child":
				markerBytes, err := json.Marshal([]string{s.Directory, ready.RunID, ready.Head})
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(marker, markerBytes, 0600); err != nil {
					t.Fatal(err)
				}
				if err = syscall.Kill(os.Getpid(), syscall.SIGKILL); err != nil {
					t.Fatal(err)
				}
				panic("survived kill")
			case arm == "expired":
				p.RestrictVerificationDeadline(time.Now().Add(-time.Second))
				p.RestrictVerificationDeadline(time.Now().Add(time.Hour))
			case arm == "cancel":
				cancel()
			}
			e = attempt()
			var got *is.VerifiedFolderDenominator
			if arm != "intact" {
				if e == nil || errors.As(e, &got) {
					t.Fatal("exposed denominator on damaged/spent claim")
				}
				if again := attempt(); again == nil || errors.As(again, &got) {
					t.Fatal("replay")
				}
				if _, _, e = s.IndexedFolderOwner(ctx, ready); e == nil {
					t.Fatal("stale owner")
				}
				return
			}
			if !errors.As(e, &got) {
				t.Fatalf("not verified: %v", e)
			}
			if got.NativePlan == nil {
				t.Fatal("large verifier failed to seal native sorted runs")
			}
			t.Logf("native staged: %+v", *got.NativePlan)
			if got.Regular != uint64(len(oracle)) || got.Ordered != fmt.Sprintf("%x", den) || got.Pages <= 820 {
				t.Fatalf("membership got=%+v want=%x", got, den)
			}
			if e = attempt(); e == nil || errors.As(e, &got) {
				t.Fatal("replay")
			}
			if _, _, e = s.IndexedFolderOwner(ctx, ready); e == nil {
				t.Fatal("stale ready")
			}
			t.Logf("pages=%d regular=%d bytes=%d debit=%d escrow=%d peakPage=%d ordered=%s last=%s elapsed=%s", got.Pages, got.Regular, got.ContentBytes, got.LogicalBytes, head.Enumeration.ReadbackReserved, got.PeakPageBytes, got.Ordered, oracle[len(oracle)-1].Path, time.Since(start))
		})
	}
}
