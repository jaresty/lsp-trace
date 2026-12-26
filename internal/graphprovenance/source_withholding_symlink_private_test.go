package graphprovenance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The shared reader admits contained symlinks. Policy membership still applies
// to the requested URI and the exact bytes must match that member's expectation.
func TestSourceWithholdingPrivateV1SymlinkCapture(t *testing.T) {
	for _, kind := range []string{"contained-equal", "contained-drift", "escape-equal"} {
		t.Run(kind, func(t *testing.T) {
			r, p, expected, workspace := withholdingFixturePrivateV1(t)
			target := filepath.Join(workspace, "z.go")
			body := []byte("package p\n")
			if kind == "contained-drift" {
				body = []byte("changed source\n")
			}
			if kind == "escape-equal" {
				target = filepath.Join(t.TempDir(), "outside.go")
			}
			if err := os.WriteFile(target, body, 0600); err != nil {
				t.Fatal(err)
			}
			link, err := filepath.Rel(workspace, target)
			if err != nil {
				t.Fatal(err)
			}
			allowed := filepath.Join(workspace, "a.go")
			if err := os.Remove(allowed); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(link, allowed); err != nil {
				t.Fatal(err)
			}
			reads := map[string]int{}
			raw, err := captureSourceWithholdingPrivateV1(context.Background(), r, p, expected, func(ctx context.Context, root *sourceRootPrivateV1, name string, limit int64) ([]byte, error) {
				reads[name]++
				return readSourcePrivateV1(ctx, root, name, limit)
			})
			if kind == "contained-drift" {
				if err == nil || raw != nil {
					t.Fatal("ASSERT_PRIVATE_SYMLINK_EXPECTED_BYTES", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			e, err := ParseSourceWithholdingPrivateV1(raw)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, row := range e.Evidence.Captures {
				if row.URI != p.Members[0].URI {
					continue
				}
				found = true
				if kind == "contained-equal" {
					if row.Status != "READABLE" || string(row.Content) != string(body) {
						t.Fatal("ASSERT_PRIVATE_CONTAINED_SYMLINK", row.Status)
					}
				} else if row.Status == "READABLE" || row.Content != nil {
					t.Fatal("ASSERT_PRIVATE_ESCAPE_NO_CONTENT")
				}
			}
			if !found || reads["z.go"] != 0 || reads["outside.go"] != 0 {
				t.Fatal("ASSERT_PRIVATE_REQUEST_MEMBERSHIP", found, reads)
			}
			if b, err := os.ReadFile(target); err != nil || string(b) != string(body) {
				t.Fatal("target mutated", err)
			}
			if kind == "contained-equal" {
				oldRaw, err := CaptureV2(context.Background(), r, workspace)
				if err != nil {
					t.Fatal(err)
				}
				var old EvidenceV2
				if err = old.UnmarshalJSON(oldRaw); err != nil {
					t.Fatal(err)
				}
				for _, row := range old.Captures {
					if row.URI == p.Members[0].URI && row.Status != "READABLE" {
						t.Fatal("ASSERT_HISTORICAL_V2_SYMLINK_CHANGED")
					}
				}
			}
		})
	}
}
