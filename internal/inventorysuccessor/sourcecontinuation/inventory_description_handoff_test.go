package sourcecontinuation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	census "lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

func descriptionHandoffFixture(t *testing.T) (string, *publication.Root, InventoryDescriptionHandoff) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	trace := []byte(`{"synthetic":true}`)
	unit := tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, ClaimCeiling: tp.PrivateSourceCeiling, ID: cat.NativeDigestV3(trace), SessionID: "synthetic", URI: "file:///synthetic/a.go", Workspace: "/synthetic", PositionEncoding: "utf-16", Body: "synthetic body", SourceDigest: cat.NativeDigestV3([]byte("synthetic body"))}
	request, err := describerequest.FormatPrivateSourceRequestCandidate(unit, 1000, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	p := SelectedEvidenceV3{ID: "synthetic", HandoffID: "synthetic", CheckpointID: "synthetic", Unit: unit, Request: request}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := publication.StoreObject(root, "inventory-description-", raw)
	if err != nil {
		t.Fatal(err)
	}
	budget, err := cat.NewObservationalCallerBudgetV3(time.Time{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, h, err := ReopenInventoryDescriptionForHandoff(context.Background(), root, ref, budget, strings.Repeat("a", 64), "synthetic", publication.StoredObject{}, publication.StoredObject{})
	if err != nil {
		t.Fatal("initial semantic validation", err)
	}
	return dir, root, h
}

func recheckDescriptionHandoff(ctx context.Context, h InventoryDescriptionHandoff) error {
	_, err := h.Recheck(ctx, h.root, h.ref, h.budget, h.run, h.lead, h.admission, h.evidence)
	return err
}

// This component fixture exercises the actual closure recorder/readers, not a
// fabricated retained semantic seal. The application's separate mutation-window
// test proves that recovery reaches this boundary after semantic validation.
func attachSyntheticReferenceClosure(t *testing.T, h *InventoryDescriptionHandoff) {
	t.Helper()
	store := func(prefix string, raw []byte) publication.StoredObject {
		ref, err := publication.StoreObject(h.root, prefix, raw)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	for _, prefix := range []string{retainedSealPrefix, retainedGroupingPrefix, RetainedWorkspaceSharedPrefixV3} {
		ref := store(prefix, []byte(`{"synthetic":"`+prefix+`"}`))
		if _, err := readInventoryDescriptionReference(context.Background(), h.root, prefix, ref, &h.reads); err != nil {
			t.Fatal(err)
		}
	}
	shared := []byte(strings.Repeat("s", RetainedWorkspaceChunkBytesV3+17))
	original := store(RetainedWorkspaceSharedPrefixV3, shared)
	index := RetainedWorkspaceSharedIndexV3{Version: RetainedWorkspaceIndexVersionV3, SourceVersion: RetainedWorkspaceStageVersionV3, SealDigest: "sha256:" + h.reads[0].ref.ID, GroupingDigest: "sha256:" + h.reads[1].ref.ID, GlobalPartition: h.reads[1].ref, Original: original, ChunkBytes: RetainedWorkspaceChunkBytesV3}
	for offset := 0; offset < len(shared); offset += RetainedWorkspaceChunkBytesV3 {
		index.Chunks = append(index.Chunks, store(RetainedWorkspaceChunkPrefixV3, shared[offset:min(offset+RetainedWorkspaceChunkBytesV3, len(shared))]))
	}
	raw, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	manifest := RetainedWorkspaceRootManifestV3{SourceVersion: index.SourceVersion, SealDigest: index.SealDigest, GroupingDigest: index.GroupingDigest, GlobalPartition: index.GlobalPartition, SharedContext: original, SharedIndex: store(RetainedWorkspaceIndexPrefixV3, raw)}
	if err = verifyRetainedWorkspaceReferencesV3(context.Background(), h.root, manifest, h.budget, &h.reads); err != nil {
		t.Fatal("initial reference validation", err)
	}
	if len(h.reads) != 6 {
		t.Fatalf("closure has %d reads, want 6", len(h.reads))
	}
}

func TestInventoryDescriptionHandoffCustodyClosure(t *testing.T) {
	for _, target := range []int{-1, 0, 1, 2, 3, 4, 5} {
		for _, mutation := range []string{"remove", "content", "length", "substitute", "symlink", "hardlink", "mode"} {
			t.Run(strings.Join([]string{[]string{"description", "seal", "grouping", "shared", "index", "chunk0", "chunk1"}[target+1], mutation}, "/"), func(t *testing.T) {
				dir, _, h := descriptionHandoffFixture(t)
				attachSyntheticReferenceClosure(t, &h)
				if err := recheckDescriptionHandoff(context.Background(), h); err != nil {
					t.Fatal("valid before mutation", err)
				}
				read := inventoryDescriptionRead{"inventory-description-", h.ref}
				if target >= 0 {
					read = h.reads[target]
				}
				path := filepath.Join(dir, read.prefix+read.ref.ID+".json")
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				switch mutation {
				case "remove":
					err = os.Remove(path)
				case "content":
					raw[0] ^= 1
					err = os.WriteFile(path, raw, 0600)
				case "length":
					err = os.WriteFile(path, append(raw, ' '), 0600)
				case "substitute":
					err = os.Remove(path)
					if err == nil {
						raw[0] ^= 1
						err = os.WriteFile(path, raw, 0600)
					}
				case "symlink", "hardlink":
					outside := filepath.Join(t.TempDir(), "outside.json")
					if err = os.WriteFile(outside, raw, 0600); err == nil {
						err = os.Remove(path)
					}
					if err == nil {
						if mutation == "symlink" {
							err = os.Symlink(outside, path)
						} else {
							err = os.Link(outside, path)
						}
					}
				case "mode":
					err = os.Chmod(path, 0644)
				}
				if err != nil {
					t.Fatal(err)
				}
				got := recheckDescriptionHandoff(context.Background(), h)
				if got == nil {
					t.Fatal("P2 changed dependency admitted after successful initial validation")
				}
				if target == -1 && !errors.Is(got, ErrDurableDescribeV1) {
					t.Fatal("description classification", got)
				}
				if read.prefix == RetainedWorkspaceSharedPrefixV3 && !errors.Is(got, ErrSelectedConsumerV3) {
					t.Fatal("shared classification", got)
				}
				t.Log("P2 changed dependency refused after successful initial validation")
			})
		}
	}
}

// This repository-owned seal is generated entirely from safe synthetic literals;
// see cmd/lsp-trace/testdata/description-review/README.md. No fixture environment
// or provider can redirect this test to retained private evidence.
func TestInventoryDescriptionHandoffRetainedReplay(t *testing.T) {
	raw, err := os.ReadFile("../../../cmd/lsp-trace/testdata/description-review/mixed-collection.json")
	if err != nil {
		t.Fatal(err)
	}
	const digest = "sha256:ff57d28796109713b5d234ad905fcadd725a64a065db10bbf8894a0504aee748"
	ctx := context.Background()
	seal, err := census.OpenMixedSeal(ctx, raw, digest)
	if err != nil {
		t.Fatal(err)
	}
	group, err := census.GroupRetainedWorkspaceMixedForVersion(ctx, seal, census.RetainedWorkspaceGroupingVersionV2)
	if err != nil {
		t.Fatal(err)
	}
	dir, root, _ := descriptionHandoffFixture(t)
	budget, err := cat.NewObservationalCallerBudgetV3(time.Time{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	run := strings.Repeat("c", 64)
	stages, op, err := StageRetainedWorkspaceReferenceOperationV3(ctx, root, run, seal, group, 1000, budget)
	if err != nil {
		t.Fatal(err)
	}
	pin := "sha256:" + strings.Repeat("1", 64)
	pins := dw.HostPinsV2{WorkerSHA256: pin, ModelSHA256: pin, GrammarSHA256: pin}
	limits := dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	evidence, _, err := op.Prepare(ctx, root, stages[0].Source, run, stages[0].Lead, "i", pins, limits, budget)
	if err != nil {
		t.Fatal(err)
	}
	answer := dw.EncodeAdapterResultV2(`{"verdict":"COMPLETE","target_role":"synthetic fixture","consumer_need":{"status":"UNRESOLVED","value":""},"provided_behavior":{"value":"authored synthetic operation","consumer_relative":false},"boundary_contribution":"test fixture only","limitations":["not a real-source semantic judgment"]}`)
	d, err := CompleteInventoryEvidence(ctx, root, evidence, run, stages[0].Lead, "i", time.Now().Add(time.Minute), budget, answer)
	if err != nil {
		t.Fatal(err)
	}
	description, err := d.Bytes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := publication.StoreObject(root, "inventory-description-", description)
	if err != nil {
		t.Fatal(err)
	}
	_, h, err := ReopenInventoryDescriptionForHandoff(ctx, root, ref, budget, run, stages[0].Lead, publication.StoredObject{}, publication.StoredObject{})
	if err != nil {
		t.Fatal("real semantic replay", err)
	}
	if len(h.reads) < 5 {
		t.Fatal("P2 incomplete replay closure", len(h.reads))
	}
	seen := map[string]bool{}
	for _, read := range h.reads {
		seen[read.prefix] = true
	}
	for _, prefix := range []string{retainedSealPrefix, retainedGroupingPrefix, RetainedWorkspaceSharedPrefixV3, RetainedWorkspaceIndexPrefixV3, RetainedWorkspaceChunkPrefixV3} {
		if !seen[prefix] {
			t.Fatal("P2 missing closure family", prefix)
		}
	}
	for i, read := range h.reads {
		t.Run(read.prefix+read.ref.ID[:8], func(t *testing.T) {
			if err := recheckDescriptionHandoff(ctx, h); err != nil {
				t.Fatal("before mutation", err)
			}
			path := filepath.Join(dir, read.prefix+read.ref.ID+".json")
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.Remove(path); err != nil {
				t.Fatal(err)
			}
			got := recheckDescriptionHandoff(ctx, h)
			_, want := ReopenInventoryDescriptionForRunV1(ctx, root, ref, budget, run, stages[0].Lead)
			if err = os.WriteFile(path, saved, 0600); err != nil {
				t.Fatal(err)
			}
			if got == nil || want == nil || got.Error() != want.Error() {
				t.Fatalf("P2 closure[%d] mapping differs: got=%v old=%v", i, got, want)
			}
			t.Log("P2 actual replay dependency removal rejected with unchanged classification")
		})
	}
	restored, err := h.Recheck(ctx, root, ref, budget, run, stages[0].Lead, publication.StoredObject{}, publication.StoredObject{})
	if err != nil {
		t.Fatal(err)
	}
	result, err := restored.Bytes(ctx)
	if err != nil || !bytes.Equal(result, description) {
		t.Fatal("P5 replay handoff changed bytes", err)
	}
	t.Log("P2 real retained replay recorded complete read closure; P5 exact semantic bytes")
}

func TestInventoryDescriptionHandoffIdentityAndAccounting(t *testing.T) {
	_, root, h := descriptionHandoffFixture(t)
	attachSyntheticReferenceClosure(t, &h)
	before, _ := h.budget.Usage()
	if err := recheckDescriptionHandoff(context.Background(), h); err != nil {
		t.Fatal(err)
	}
	after, _ := h.budget.Usage()
	want := uint64(h.ref.Bytes) * 3
	for _, read := range h.reads {
		want += uint64(read.ref.Bytes) * 2
	}
	if after-before != want {
		t.Fatalf("P5 custody observation %d want %d", after-before, want)
	}
	otherDir := t.TempDir()
	if err := os.Chmod(otherDir, 0700); err != nil {
		t.Fatal(err)
	}
	other, err := publication.OpenRoot(otherDir)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	// Populate the other root with identical valid objects. Root isolation must
	// fail on the capability binding, not a missing file or privacy precondition.
	for _, read := range append([]inventoryDescriptionRead{{"inventory-description-", h.ref}}, h.reads...) {
		raw, err := publication.ReadObject(root, read.prefix, read.ref)
		if err != nil {
			t.Fatal(err)
		}
		if ref, err := publication.StoreObject(other, read.prefix, raw); err != nil || ref != read.ref {
			t.Fatal("other root precondition", err)
		}
	}
	for _, which := range []string{"root", "run", "lead", "description", "admission", "evidence", "budget", "zero"} {
		t.Run(which, func(t *testing.T) {
			r, ref, b, run, lead, a, e := root, h.ref, h.budget, h.run, h.lead, h.admission, h.evidence
			candidate := h
			switch which {
			case "root":
				r = other
			case "run":
				run = strings.Repeat("b", 64)
			case "lead":
				lead = "another"
			case "description":
				ref.Bytes++
			case "admission":
				a = h.ref
			case "evidence":
				e = h.ref
			case "budget":
				b, _ = cat.NewObservationalCallerBudgetV3(time.Time{}, 0)
			case "zero":
				candidate = InventoryDescriptionHandoff{}
			}
			if _, err := candidate.Recheck(context.Background(), r, ref, b, run, lead, a, e); !errors.Is(err, ErrDurableDescribeV1) {
				t.Fatal("P2 handoff identity accepted", err)
			}
		})
	}
	d, err := h.description.Bytes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := publication.ReadObject(root, "inventory-description-", h.ref)
	if err != nil || !bytes.Equal(d, raw) {
		t.Fatal("P5 description bytes changed", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := recheckDescriptionHandoff(ctx, h); !errors.Is(err, ErrDurableDescribeV1) {
		t.Fatal("P3 canceled custody read admitted", err)
	}
	t.Log("P2 identity isolation; P3 cancellation; P5 exact bytes and actual custody work")
}
