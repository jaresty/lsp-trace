package main

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// The entire executable must shed the retired reader, not just inventory.go.
func TestRetiredInventoryViewDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", ".", "lsp-trace/inventory")
	cmd.Env = append(cmd.Environ(), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off")
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("dependency listing: %v\n%s", err, raw)
	}
	for _, p := range strings.Fields(string(raw)) {
		if p == "lsp-trace/internal/inventoryview" {
			t.Error("retired inventoryview remains in production dependency closure")
		}
	}
}

func TestRetiredInventoryReadingRoutes(t *testing.T) {
	for _, args := range [][]string{
		{"inventory", "absent-inventory", "overview"},
		{"durable", "inventory-context", "absent-inventory", "anchor", "--store", "absent-store", "--snapshot", strings.Repeat("a", 64)},
		{"durable", "inventory-consumer", "absent-inventory", "anchor", "--store", "absent-store", "--snapshot", strings.Repeat("a", 64)},
	} {
		t.Run(strings.Join(args[:2], "/"), func(t *testing.T) {
			var out, diagnostic bytes.Buffer
			// Nil dependencies deliberately make legacy setup impossible. Retirement
			// must be classified before any owner factory, store or input dispatch.
			code := runCensusWithDependencies(args, &out, &diagnostic, censusRunnerDependencies{})
			retired := strings.Contains(diagnostic.String(), "unknown census command")
			if args[0] == "durable" {
				var d censusCLIDiagnostic
				retired = json.Unmarshal(diagnostic.Bytes(), &d) == nil && d.Stage == censusStageSyntax
			}
			if code == 0 || out.Len() != 0 || !retired {
				t.Fatalf("retired route reached old dispatch: code=%d out=%q diagnostic=%q", code, out.String(), diagnostic.String())
			}
		})
	}
}
