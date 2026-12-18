package sourcecontinuation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"lsp-trace/internal/describerequest"
	dw "lsp-trace/internal/describeworker"
	cat "lsp-trace/internal/provisionalfeaturecatalog"
	"lsp-trace/internal/publication"
	tp "lsp-trace/internal/targetpacket"
)

func TestRetainedReferenceV3UnavailableRootSlot(t *testing.T) {
	unit, err := retainedReferenceRootUnitV3(map[string]tp.PrivateSourceUnit{}, "")
	if err != nil || unit.Body != "" {
		t.Fatalf("unresolved root must retain unavailable slot: %v", err)
	}
	if _, err = retainedReferenceRootUnitV3(map[string]tp.PrivateSourceUnit{}, "missing-nonempty-node"); err == nil {
		t.Fatal("unknown nonempty root identity accepted")
	}
}

func TestRetainedReferenceV3ActualBounds(t *testing.T) {
	unit := tp.PrivateSourceUnit{Version: tp.PrivateSourceVersion, ClaimCeiling: tp.PrivateSourceCeiling, ID: "sha256:" + strings.Repeat("1", 64), SourceDigest: "sha256:" + strings.Repeat("2", 64), Body: "fixture"}
	prefix := len(describerequest.VariantEPromptPrefix) + len(describerequest.RetainedReferenceInstructions)
	empty := `{"x":""}`
	manifest := []byte(`{"x":"` + strings.Repeat("a", (1<<20)-prefix-len(empty)) + `"}`)
	q, err := describerequest.FormatRetainedWorkspaceReferenceRequest(unit, manifest, 1000, 1<<20)
	if err != nil || q.Envelope.InputBytes != 1<<20 || len(q.Envelope.Prompt) != 1<<20 {
		t.Fatalf("exact actual prompt bound: %d %v", q.Envelope.InputBytes, err)
	}
	if _, err = describerequest.FormatRetainedWorkspaceReferenceRequest(unit, manifest, 1000, (1<<20)-1); !errors.Is(err, describerequest.ErrRetainedReferenceBound) {
		t.Fatal("oversized prompt must be typed refusal", err)
	}
	ctx := context.Background()
	root, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	pins := dw.HostPinsV2{WorkerSHA256: "sha256:" + strings.Repeat("1", 64), ModelSHA256: "sha256:" + strings.Repeat("1", 64), GrammarSHA256: "sha256:" + strings.Repeat("1", 64)}
	limits := dw.SuppliedResponseLimits{MaxAdapterBytes: 4096, MaxSemanticBytes: 2048}
	for _, n := range []int{1000, 180000} {
		unit.Body = strings.Repeat("\"", n)
		raw, e := json.Marshal(struct{ RootUnit tp.PrivateSourceUnit }{unit})
		if e != nil {
			t.Fatal(e)
		}
		unit.ID = cat.NativeDigestV3(raw)
		q, e = describerequest.FormatRetainedWorkspaceReferenceRequest(unit, raw, 1000, 1<<20)
		if e != nil {
			t.Fatal("actual escaped prompt fits", e)
		}
		if !strings.HasSuffix(q.Envelope.Prompt, string(raw)) || len(unit.Body) != n {
			t.Fatal("source truncation")
		}
		budget, _ := cat.NewObservationalCallerBudgetV3(time.Now().Add(time.Minute), 0)
		ref, _, e := retainMixedSelectionSchema(ctx, root, strings.Repeat("a", 64), "bounds-root", MixedFolderSelection{unit: unit, request: q, trace: raw}, "i", pins, limits, budget, RetainedWorkspaceEvidenceVersionV3)
		if n == 1000 {
			if e != nil || ref.Bytes > 1<<20 {
				t.Fatal("small escaping-heavy evidence refused", e)
			}
		} else if !errors.Is(e, ErrSelectedConsumerV3) {
			t.Fatal("actual escaped evidence must refuse above 1 MiB", e)
		}
	}
}
