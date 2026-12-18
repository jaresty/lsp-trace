//go:build darwin || linux

package applicationinventory

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
)

const eightRootCase = "/Users/schwa/dev/disposable-rss-policy-efP8RV"
const eightRootHandoffVersion = "test-only-eight-root-closed-producer-v1"

type eightRootJoin struct {
	NodeID, RootSHA256 string
	Root               census.MixedRootRef
	CensusOrdinal      int
	Lead               string
	Description        publication.StoredObject
}
type eightRootHandoff struct {
	Version, TestID, Directory, RunID, TaskID string
	Device, Inode                             uint64
	Closed                                    bool
	HeadSHA256, PublicationSHA256             string
	State, Manifest                           publication.StoredObject
	Inputs                                    map[string]string
	Records                                   []eightRootJoin
}

func eightRootPrivate(path string, dir bool) (uint64, uint64, error) {
	info, e := os.Lstat(path)
	if e != nil {
		return 0, 0, e
	}
	mode := os.FileMode(0600)
	if dir {
		mode = 0700
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || info.Mode().Perm() != mode || info.IsDir() != dir || (!dir && !info.Mode().IsRegular()) {
		return 0, 0, fmt.Errorf("private test custody refused: %s", path)
	}
	real, e := filepath.EvalSymlinks(path)
	if e != nil || real != path {
		return 0, 0, fmt.Errorf("noncanonical test path: %s: %v", path, e)
	}
	return uint64(stat.Dev), uint64(stat.Ino), nil
}
func eightRootEvidenceDir(t *testing.T) string {
	t.Helper()
	d := os.Getenv("LSP_TRACE_RETAINED_EIGHT_ROOT_SCRATCH")
	// Reject foreign paths before any filesystem operation. This is a fixed,
	// local qualification fixture, not an interface for arbitrary owner stores.
	if os.Getenv("LSP_TRACE_RETAINED_EIGHT_ROOT_CASE") != eightRootCase || filepath.Dir(d) != eightRootCase || !strings.HasPrefix(filepath.Base(d), "retained-describe-v4-split.") || filepath.Clean(d) != d {
		t.Fatal("explicit dedicated eight-root test scratch required")
	}
	if _, _, e := eightRootPrivate(d, true); e != nil {
		t.Fatal(e)
	}
	return d
}
func eightRootWriteExclusive(path string, raw []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(raw); e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	return closeErr
}
func eightRootHash(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
func eightRootHashFile(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		return "", e
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func eightRootCreate(t *testing.T, evidence string) (DurableStore, eightRootHandoff) {
	t.Helper()
	var token [16]byte
	if _, e := rand.Read(token[:]); e != nil {
		t.Fatal(e)
	}
	id := fmt.Sprintf("%x", token)
	if e := eightRootWriteExclusive(filepath.Join(evidence, "producer-started"), []byte(id)); e != nil {
		t.Fatal("no retry/reuse of producer scratch", e)
	}
	d, e := os.MkdirTemp(evidence, "store-")
	if e != nil {
		t.Fatal(e)
	}
	dev, ino, e := eightRootPrivate(d, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = eightRootWriteExclusive(filepath.Join(d, "eight-root-test-identity"), []byte(id)); e != nil {
		t.Fatal(e)
	}
	root, e := publication.OpenRoot(d)
	if e != nil {
		t.Fatal(e)
	}
	return DurableStore{Root: root, Directory: d}, eightRootHandoff{Version: eightRootHandoffVersion, TestID: id, Directory: d, Device: dev, Inode: ino}
}

// Snapshot checks use normal store readers. No accounting fields are masked:
// Work's observational budget is local; this pair authorizes no persisted debit.
func eightRootCheck(ctx context.Context, s DurableStore, h eightRootHandoff) error {
	head, raw, e := s.headContext(ctx, h.RunID)
	if e != nil {
		return e
	}
	if head.TaskID != h.TaskID || head.Sequence != 11 || head.Phase != "Published" || head.State != h.State || head.Manifest != h.Manifest || eightRootHash(raw) != h.HeadSHA256 {
		return fmt.Errorf("handoff head/state/manifest identity mismatch")
	}
	task, e := s.Task(ctx, h.RunID, h.TaskID)
	if e != nil {
		return e
	}
	if task.Status != "PUBLISHED" {
		return fmt.Errorf("handoff task not published")
	}
	if _, e = publication.ReadObject(s.Root, "inventory-state-", h.State); e != nil {
		return e
	}
	if e = func() (err error) {
		root, e := publication.OpenRoot(filepath.Join(s.Directory, "inventory-output-"+h.RunID))
		if e != nil {
			return e
		}
		defer func() {
			if ce := root.Close(); err == nil {
				err = ce
			}
		}()
		raw, e := publication.ReadVerifiedBoundFileChecked(root, "manifest.json", 65536)
		if e != nil {
			return e
		}
		if eightRootHash(raw) != h.PublicationSHA256 || eightRootHash(raw) != h.Manifest.ID || len(raw) != h.Manifest.Bytes {
			return fmt.Errorf("publication manifest digest mismatch")
		}
		var m PublicationManifestV3
		if e = json.Unmarshal(raw, &m); e != nil {
			return e
		}
		if len(m.Artifacts) != 5 || m.Authority != 0 || m.Accepted || m.Completeness != "UNKNOWN" || m.Absence != "PROHIBITED" {
			return fmt.Errorf("publication qualification mismatch")
		}
		for _, a := range m.Artifacts {
			raw, e = publication.ReadVerifiedBoundFileChecked(root, a.Name, int64(a.Bytes))
			if e != nil {
				return e
			}
			if "sha256:"+eightRootHash(raw) != a.SHA256 {
				return fmt.Errorf("published artifact changed: %s", a.Name)
			}
		}
		return nil
	}(); e != nil {
		return e
	}
	work, e := s.Work(ctx, h.RunID)
	if e != nil {
		return e
	}
	if len(work.Records) != 8 || len(h.Records) != 8 {
		return fmt.Errorf("handoff eight-record denominator mismatch")
	}
	nodes := map[string]bool{}
	leads := map[string]bool{}
	bindings := map[census.MixedRootRef]bool{}
	for i, r := range work.Records {
		join := h.Records[i]
		if join.Lead == "" || join.NodeID == "" || leads[join.Lead] || nodes[join.NodeID] || bindings[join.Root] || r.LeadID != join.Lead || r.Status != "COMPLETED" || r.Description == nil || *r.Description != join.Description {
			return fmt.Errorf("handoff root/lead/description mismatch at %d", i)
		}
		leads[join.Lead] = true
		nodes[join.NodeID] = true
		bindings[join.Root] = true
		packet, e := s.RecordPacket(ctx, r.Binding)
		if e != nil {
			return e
		}
		m, e := sc.ParseRetainedWorkspaceReferenceEvidenceV4(packet.Evidence, h.RunID, r.LeadID)
		if e != nil {
			return e
		}
		rootBytes, e := json.Marshal(m.Root)
		if e != nil {
			return e
		}
		if m.RootIndex != i || m.Root.NodeID != join.NodeID || m.Root.Projection.Root != join.Root || m.Root.Projection.CensusOrdinal != join.CensusOrdinal || eightRootHash(rootBytes) != join.RootSHA256 {
			return fmt.Errorf("handoff root evidence mismatch at %d", i)
		}
		if _, e = publication.ReadObject(s.Root, "inventory-description-", join.Description); e != nil {
			return e
		}
	}
	_, after, e := s.headContext(ctx, h.RunID)
	if e != nil {
		return e
	}
	if eightRootHash(after) != h.HeadSHA256 {
		return fmt.Errorf("unexpected persisted head/accounting mutation")
	}
	return nil
}

func TestRetainedDescribeV4EightRootReopen(t *testing.T) {
	if os.Getenv("LSP_TRACE_RETAINED_EIGHT_ROOT_CASE") == "" {
		t.Skip("explicit eight-root retained fixture opt-in absent; not qualification")
	}
	evidence := eightRootEvidenceDir(t)
	start := time.Now()
	last := "none"
	run := func(name string, fn func(context.Context) error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		at := time.Now()
		t.Logf("START %s elapsed=%s last_completed=%s", name, time.Since(start), last)
		if e := fn(ctx); e != nil {
			t.Fatalf("FAIL %s elapsed=%s last_completed=%s error_type=%T error=%v context_error=%v", name, time.Since(start), last, e, e, ctx.Err())
		}
		last = name
		t.Logf("PASS %s stage_elapsed=%s total_elapsed=%s", name, time.Since(at), time.Since(start))
	}
	var h eightRootHandoff
	var s DurableStore
	var handoffRaw []byte
	run("handoff-admission", func(ctx context.Context) error {
		path := filepath.Join(evidence, "handoff.json")
		if _, _, e := eightRootPrivate(path, false); e != nil {
			return e
		}
		info, e := os.Stat(path)
		if e != nil {
			return e
		}
		if info.Size() < 1 || info.Size() > 65536 {
			return fmt.Errorf("handoff size outside bound")
		}
		handoffRaw, e = os.ReadFile(path)
		if e != nil {
			return e
		}
		expected := os.Getenv("LSP_TRACE_RETAINED_EIGHT_ROOT_HANDOFF_SHA256")
		if len(expected) != 64 || eightRootHash(handoffRaw) != expected {
			return fmt.Errorf("missing/mismatched independently supplied handoff digest")
		}
		t.Logf("HANDOFF_CONSUMER sha256=%s", expected)
		dec := json.NewDecoder(bytes.NewReader(handoffRaw))
		dec.DisallowUnknownFields()
		if e = dec.Decode(&h); e != nil {
			return e
		}
		if e = dec.Decode(new(any)); e != io.EOF {
			return fmt.Errorf("handoff trailing content")
		}
		if h.Version != eightRootHandoffVersion || !h.Closed || len(h.TestID) != 32 || !validDurableID(h.RunID) || !validDurableID(h.TaskID) || filepath.Dir(h.Directory) != evidence || !strings.HasPrefix(filepath.Base(h.Directory), "store-") || filepath.Clean(h.Directory) != h.Directory {
			return fmt.Errorf("incomplete/foreign handoff")
		}
		dev, ino, e := eightRootPrivate(h.Directory, true)
		if e != nil {
			return e
		}
		if dev != h.Device || ino != h.Inode {
			return fmt.Errorf("different scratch store inode")
		}
		for _, p := range []string{filepath.Join(evidence, "producer-started"), filepath.Join(h.Directory, "eight-root-test-identity")} {
			if _, _, e = eightRootPrivate(p, false); e != nil {
				return e
			}
			v, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			if string(v) != h.TestID {
				return fmt.Errorf("producer/store identity mismatch")
			}
		}
		if len(h.Inputs) != 2 || h.Inputs["record-cli-three-observed.6ny_as15/mixed-collection.json"] != "c2fe8b0131bc38a3c916410ed68b3361c01d553d00dd70bc3d131c76f835eb25" || h.Inputs["offline-complete-pins.aFYK97/fixture-config.json"] != "fcc597b3be4a81c8646dd6c43f7bafae43d6c6c3debe75e6e0bfc1f07a95f751" {
			return fmt.Errorf("input identity mismatch")
		}
		for name, want := range h.Inputs {
			got, e := eightRootHashFile(filepath.Join(eightRootCase, name))
			if e != nil {
				return e
			}
			if got != want {
				return fmt.Errorf("immutable input mismatch %s", name)
			}
			t.Logf("INPUT_BEFORE %s sha256=%s", name, got)
		}
		root, e := publication.OpenRoot(h.Directory)
		if e != nil {
			return e
		}
		s = DurableStore{Root: root, Directory: h.Directory}
		t.Cleanup(func() {
			if e := root.Close(); e != nil {
				t.Error(e)
			}
		})
		// Producer already exercised Result. Verify the same bound artifact bytes
		// here without requesting Result's additional persisted accounting debit.
		return eightRootCheck(ctx, s, h)
	})
	for i := 0; i < 8; i++ {
		run(fmt.Sprintf("reopen-%d", i+1), func(ctx context.Context) error {
			work, e := s.Work(ctx, h.RunID)
			if e != nil {
				return e
			}
			if len(work.Records) != 8 {
				return fmt.Errorf("P4 final record count changed")
			}
			r := work.Records[i]
			join := h.Records[i]
			if r.Description == nil || r.LeadID != join.Lead || *r.Description != join.Description {
				return fmt.Errorf("P4 missing/mismatched completed description")
			}
			end, _ := ctx.Deadline()
			b, e := cat.NewObservationalCallerBudgetV3(end, 0)
			if e != nil {
				return e
			}
			_, e = sc.ReopenInventoryDescriptionForRunV1(ctx, s.Root, *r.Description, b, h.RunID, r.LeadID)
			return e
		})
	}
	run("unchanged-after-eight", func(ctx context.Context) error {
		if e := eightRootCheck(ctx, s, h); e != nil {
			return e
		}
		raw, e := os.ReadFile(filepath.Join(evidence, "handoff.json"))
		if e != nil {
			return e
		}
		if !bytes.Equal(raw, handoffRaw) {
			return fmt.Errorf("handoff changed")
		}
		for name, want := range h.Inputs {
			got, e := eightRootHashFile(filepath.Join(eightRootCase, name))
			if e != nil {
				return e
			}
			if got != want {
				return fmt.Errorf("immutable input changed %s", name)
			}
			t.Logf("INPUT_AFTER %s sha256=%s", name, got)
		}
		t.Logf("HEAD_BEFORE_AFTER sha256=%s; exact accounting/state/publication/description identities unchanged", h.HeadSHA256)
		return nil
	})
	t.Logf("PASS eight-root consumer; same producer store; all eight reopened; controlled answers only; elapsed=%s", time.Since(start))
}
