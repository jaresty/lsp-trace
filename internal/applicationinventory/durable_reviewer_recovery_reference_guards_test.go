//go:build darwin || linux

package applicationinventory

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/publication"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewerRecoveryReferenceGuards(t *testing.T) {
	for _, kind := range []string{"substitution", "length", "missing-blob", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			s, q, p := correctionStoppedPlan(t)
			ctx := context.Background()
			target := "artifact-target:catalog-base.json"
			switch kind {
			case "substitution":
				p.ArtifactRefs[0].Object.ID = strings.Repeat("f", 64)
			case "length":
				p.ArtifactRefs[0].Object.Bytes++
			case "missing-blob":
				if e := os.Remove(filepath.Join(s.Directory, recoveryArtifactPrefixes[4]+p.ArtifactRefs[4].Object.ID+".json")); e != nil {
					t.Fatal(e)
				}
			}
			if kind == "substitution" || kind == "length" {
				// Reopen a canonical, independently matching acknowledgement so this test
				// reaches reference admission rather than merely detecting plan tampering.
				var manifest PublicationManifestV3
				if strictInventory(p.Manifest, &manifest) != nil {
					t.Fatal("fixture manifest")
				}
				manifest.Artifacts[0].SHA256 = "sha256:" + p.ArtifactRefs[0].Object.ID
				manifest.Artifacts[0].Bytes = p.ArtifactRefs[0].Object.Bytes
				mr, _ := json.Marshal(manifest)
				ref, e := publication.StoreObject(s.Root, "inventory-publication-manifest-", mr)
				if e != nil {
					t.Fatal(e)
				}
				p.Head.Manifest = ref
				p.Manifest = mr
				correctionWritePlan(t, s, q, p)
				path := filepath.Join(s.Directory, recoveryName(q.Binding.RunID, "ledger-tip"))
				raw, e := os.ReadFile(path)
				if e != nil {
					t.Fatal(e)
				}
				var tip reviewerRecoveryTip
				if strictInventory(raw, &tip) != nil || tip.Plan == nil {
					t.Fatal("fixture tip")
				}
				raw, _ = json.Marshal(p)
				tip.Plan.Plan = recoveryReference(raw)
				tip.Plan.HeadSHA256 = recoveryDigest(p.Head)
				raw, _ = json.Marshal(tip)
				if e = os.WriteFile(path, raw, 0600); e != nil {
					t.Fatal(e)
				}
				i, e := s.recoveryIntent(ctx, q.Binding.RunID)
				if e != nil {
					t.Fatal(e)
				}
				ack, e := s.recoveryAck(ctx, i)
				if e != nil || ack.Plan != tip.Plan.Plan {
					t.Fatal("P2 acknowledgement did not reopen", e)
				}
			}
			reads := 0
			if kind == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				defer cancel()
				ctx = context.WithValue(ctx, recoveryObservationKey{}, func(at string) {
					if at == target {
						cancel()
					}
					if strings.HasPrefix(at, "payload:inventory-catalog-") {
						reads++
					}
				})
			} else {
				ctx = context.WithValue(ctx, recoveryObservationKey{}, func(at string) {
					if at == target {
						reads++
					}
				})
			}
			_, e := s.RecoverReviewerPublication(ctx, q)
			if e == nil {
				t.Fatal("P2 substituted or missing artifact accepted")
			}
			if kind == "cancel" && !errors.Is(e, context.Canceled) {
				t.Fatal("P2 cancellation cause", e)
			}
			if kind != "missing-blob" && reads != 0 {
				t.Fatal("P2 unchecked artifact target opened", reads, e)
			}
			if _, e = os.Lstat(filepath.Join(s.Directory, "inventory-output-"+q.Binding.RunID)); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("P2 refusal published")
			}
		})
	}
}

func TestReviewerRecoveryReferencePlanCrash(t *testing.T) {
	s, q, h := reviewerRecoveryFixture(t)
	raw, _ := json.Marshal(q)
	request := filepath.Join(t.TempDir(), "request.json")
	if e := os.WriteFile(request, raw, 0600); e != nil {
		t.Fatal(e)
	}
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(exe, "-test.run=^TestReviewerRecoveryProcessConcurrency$", "-test.count=1")
	cmd.Env = append(os.Environ(), "REVIEWER_OWNER_TEST_STORE="+s.Directory, "REVIEWER_OWNER_TEST_REQUEST="+request, "REVIEWER_OWNER_TEST_CUT=plan-blobs")
	out, e := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(e, &exit) || exit.ExitCode() != 73 {
		t.Fatalf("P2 missing actual blob cut %v %s", e, out)
	}
	task, e := s.RecoverReviewerPublication(context.Background(), q)
	if e != nil || task.Sequence != h.Sequence+1 {
		t.Fatal("P2 blob cut did not resume", e)
	}
	if _, e = s.Result(context.Background(), task.RunID, task.TaskID); e != nil {
		t.Fatal(e)
	}
}
