//go:build darwin

package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	product "lsp-trace/internal/privatehostproductv3"
)

func TestHostProductResumeRuntimeGrantPreflight(t *testing.T) {
	for _, tc := range []struct{ name, phase, class string }{
		{"intact", "RETAINED_TRANSFER_READ", "TRANSFER_REFUSED"},
		{"mismatched", "RETAINED_RUNTIME_PREFLIGHT", "RETAINED_RUNTIME_ADMISSION_REFUSED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Early delivery can write reports and mailbox state. Never reuse a root.
			r, path, _ := hostProductCLIRequestFixture(t)
			var out, stderr bytes.Buffer
			if code := runPrivateHostProductV3([]string{"setup", path}, nil, io.Discard, &stderr); code != 0 {
				t.Fatalf("setup returned %d: %s", code, &stderr)
			}
			mailbox := hostProductMailboxV3(r)
			for _, role := range []string{"interpreter", "reviewer"} {
				if err := product.MarkReady(mailbox.Directory, product.Ready{Protocol: product.Protocol, Role: role, LaunchID: "controlled-" + role, PromptSHA256: product.PromptDigest(role)}); err != nil {
					t.Fatal(err)
				}
			}
			if err := mailbox.CheckReady(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(r.AuxiliaryRoot, "transfer.json")); !os.IsNotExist(err) {
				t.Fatalf("expected absent transfer: %v", err)
			}
			if r.RuntimeGrantSHA256 != hostProductRequestDigestV3(r) {
				t.Fatal("fixture grant was not intact")
			}
			if tc.name == "mismatched" {
				r.RuntimeGrantSHA256 = "refused"
			}
			body, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			stderr.Reset()
			code := runPrivateHostProductV3([]string{"resume", path}, nil, &out, &stderr)
			var report product.Report
			if err := json.Unmarshal(out.Bytes(), &report); err != nil {
				t.Fatalf("resume report: %v (code %d, stderr %s)", err, code, &stderr)
			}
			if code != 1 || report.Profile != product.Profile || report.Status != "FAILED" || report.Failure == nil || report.Failure.Phase != tc.phase || report.Failure.Class != tc.class {
				t.Fatalf("resume: code=%d profile=%q status=%q failure=%+v; want exit 1 and FAILED at %s/%s", code, report.Profile, report.Status, report.Failure, tc.phase, tc.class)
			}
		})
	}
}
