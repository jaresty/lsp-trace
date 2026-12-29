package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureRepair(t *testing.T) {
	for _, name := range []string{"empty-separated", "empty-then-repeated", "repeated-then-empty"} {
		t.Run(name, func(t *testing.T) {
			args := []string{"scope", "dest", "--queries", ""}
			if name == "empty-then-repeated" {
				args = append(args, "--queries", "plan.json")
			}
			if name == "repeated-then-empty" {
				args = []string{"scope", "dest", "--queries", "plan.json", "--queries", ""}
			}
			if _, _, _, err := parseCaptureArgs(args); err == nil {
				t.Fatal("R8: explicit empty/repeated plan accepted")
			}
		})
	}
	t.Run("empty-plan-no-effects", func(t *testing.T) {
		scope, dest, _ := captureCLISetup(t)
		var out, stderr bytes.Buffer
		code := run([]string{"census", "capture", scope, dest, "--queries", ""}, &out, &stderr)
		captureCheck(t, "P6-empty-plan-exit", func() bool { return code == 2 })
		_, err := os.Stat(filepath.Join(dest, "capture.json"))
		captureCheck(t, "P6-empty-plan-no-effects", func() bool { return os.IsNotExist(err) })
	})
}
