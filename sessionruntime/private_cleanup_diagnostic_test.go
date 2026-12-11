package sessionruntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPrivateCleanupPrefixEvidence(t *testing.T) {
	for _, s := range []string{"manager_shutdown", "context", "workers", ""} {
		t.Run(s, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if s == "context" || s == "manager_shutdown" {
				cancel()
			}
			got := privateCleanupPrefix(func(context.Context) error {
				if s == "manager_shutdown" {
					return errors.New("controlled")
				}
				return nil
			}, ctx, func() int {
				if ctx.Err() != nil {
					t.Fatal("evaluated workers after short circuit")
				}
				if s == "workers" {
					return 1
				}
				return 0
			})
			if got != s {
				t.Fatal(got)
			}
		})
	}
}
func TestPrivateCleanupRefusalWire(t *testing.T) {
	w := new(privateDiscoveryWindow)
	w.cleanupDiagnostic.FirstFailed = "manager_shutdown"
	e := w.refusalError(PrivateDiscoveryCleanup, true)
	d, ok := PrivateDiscoveryRefusalFromError(w.refusalErrorFrom(e, PrivateDiscoveryUnknownStage, false))
	if !ok || !d.Valid() {
		t.Fatal("lost refusal")
	}
	p, err := json.Marshal(d)
	if err != nil || !strings.Contains(string(p), `"first_failed":"manager_shutdown"`) || strings.Contains(string(p), "latest_helper") || len(p) > 512 {
		t.Fatal(string(p), err)
	}
	d.CleanupDiagnostic.FirstFailed = "unbounded"
	if d.Valid() {
		t.Fatal("invalid class accepted")
	}
	d.CleanupDiagnostic = PrivateCleanupDiagnostic{}
	p, _ = json.Marshal(d)
	if strings.Contains(string(p), "cleanup_diagnostic") {
		t.Fatal("invented legacy facts")
	}
}
