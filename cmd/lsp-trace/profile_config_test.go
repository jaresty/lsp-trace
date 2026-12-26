package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func writeProfileConfig(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func withProfileDiscovery(t *testing.T) (workspace, userConfig string) {
	t.Helper()
	workspace = t.TempDir()
	userConfig = configureGlobalFixture(t, t.TempDir(), "")
	return workspace, userConfig
}

func TestProfileDefaultDiscoveryAndFieldPrecedence(t *testing.T) {
	workspace, user := withProfileDiscovery(t)
	writeProfileConfig(t, user, "artifact_store="+strconv.Quote(t.TempDir())+`
[profiles.go]
command = "user-server"
args = ["user-arg"]
env = ["TOKEN"]
language_ids = ["go"]
`)
	writeProfileConfig(t, filepath.Join(workspace, ".lsp-trace.toml"), `[profiles.go]
command = "project-server"
args = ["project-arg"]
`)
	t.Setenv("TOKEN", "super-secret")
	cfg, err := parseTrace([]string{"--workspace", workspace, "--profile", "go", "--server-arg", "cli-arg", "--at", "main.go:1:1"})
	if err != nil {
		t.Fatalf("ASSERT_PROFILE_DISCOVERY_PRECEDENCE: %v", err)
	}
	if cfg.command != "project-server" || !reflect.DeepEqual([]string(cfg.args), []string{"cli-arg"}) || cfg.languageID != "go" || !reflect.DeepEqual([]string(cfg.env), []string{"TOKEN=super-secret"}) {
		t.Fatalf("ASSERT_PROFILE_DISCOVERY_PRECEDENCE: cfg=%#v", cfg)
	}
}

func TestProfileExplicitConfigReplacesDiscovery(t *testing.T) {
	workspace, user := withProfileDiscovery(t)
	store := t.TempDir()
	writeProfileConfig(t, user, "artifact_store="+strconv.Quote(store)+`
[profiles.p]
command = "user"
`)
	writeProfileConfig(t, filepath.Join(workspace, ".lsp-trace.toml"), `[profiles.p]
command = "project"
`)
	explicit := filepath.Join(t.TempDir(), "explicit.toml")
	writeProfileConfig(t, explicit, `[profiles.p]
command = "explicit"
`)
	cfg, err := parseTrace([]string{"--workspace", workspace, "--config", explicit, "--profile", "p", "--at", "main.go:1:1"})
	if err != nil || cfg.command != "explicit" || cfg.artifactStore != store {
		t.Fatalf("ASSERT_EXPLICIT_CONFIG_REPLACEMENT: command=%q store=%q err=%v", cfg.command, cfg.artifactStore, err)
	}
}

func TestProfileStrictDecodeAndLookupFailures(t *testing.T) {
	workspace, _ := withProfileDiscovery(t)
	cases := []struct{ name, body, profile, want string }{
		{"unknown", "[profiles.p]\ncommand=\"s\"\nunknown=true\n", "p", "unknown"},
		{"malformed", "[profiles.p\ncommand=\"s\"\n", "p", "TOML"},
		{"missing", "[profiles.other]\ncommand=\"s\"\n", "p", "profile"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			writeProfileConfig(t, path, tc.body)
			_, err := parseTrace([]string{"--workspace", workspace, "--config", path, "--profile", tc.profile, "--at", "main.go:1:1"})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Fatalf("ASSERT_PROFILE_FAIL_CLOSED_%s: err=%v", tc.name, err)
			}
		})
	}
}

func TestProfileEnvironmentReferencesAndSecretNonPersistence(t *testing.T) {
	workspace, _ := withProfileDiscovery(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	// The only executable provider is the exact-anchored fake peer in this test binary.
	writeProfileConfig(t, path, "[profiles.p]\ncommand="+strconv.Quote(os.Args[0])+"\n"+`args = ["-test.run=^TestFakeLanguageServerProcess$"]
env = ["TOKEN", "AUTH=${AUTH}", "LSP_TRACE_FAKE_SERVER=${PROFILE_FAKE_ENABLE}", "LSP_TRACE_FAKE_SCENARIO=${PROFILE_FAKE_SCENARIO}"]
`)
	t.Setenv("TOKEN", "token-secret")
	t.Setenv("AUTH", "auth-secret")
	t.Setenv("PROFILE_FAKE_ENABLE", "1")
	t.Setenv("PROFILE_FAKE_SCENARIO", "slice-symbol")
	args := []string{"--workspace", workspace, "--config", path, "--profile", "p", "--at", "main.go:1:1", "--down-depth", "0", "--up-depth", "0"}
	cfg, err := parseTrace(args)
	if err != nil {
		t.Fatalf("ASSERT_PROFILE_ENV_REFERENCES: %v", err)
	}
	if !reflect.DeepEqual([]string(cfg.env), []string{"TOKEN=token-secret", "AUTH=auth-secret", "LSP_TRACE_FAKE_SERVER=1", "LSP_TRACE_FAKE_SCENARIO=slice-symbol"}) {
		t.Fatalf("ASSERT_PROFILE_ENV_REFERENCES: env=%q", cfg.env)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	encoded, stderr, code := captureRun(t, append([]string{"trace"}, args...))
	if code != 0 || stderr != "" || encoded == "" {
		t.Fatalf("controlled profile trace: code=%d stderr=%q stdout=%q", code, stderr, encoded)
	}
	admitPublicNative(t, cfg.artifactStore, []byte(encoded))
	if strings.Contains(encoded, "token-secret") || strings.Contains(encoded, "auth-secret") {
		t.Fatalf("ASSERT_PROFILE_SECRET_NON_PERSISTENCE: %s", encoded)
	}

	if err := os.Unsetenv("AUTH"); err != nil {
		t.Fatal(err)
	}
	_, err = parseTrace(args)
	if err == nil || !strings.Contains(err.Error(), "AUTH") {
		t.Fatalf("ASSERT_PROFILE_MISSING_ENV: %v", err)
	}

	writeProfileConfig(t, path, `[profiles.p]
command = "server"
env = ["TOKEN=plaintext"]
`)
	_, err = parseTrace(args)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "environment") {
		t.Fatalf("ASSERT_PROFILE_PLAINTEXT_SECRET_REJECTED: %v", err)
	}
}

func TestProfileTraceExplicitSelectionAndServerOverride(t *testing.T) {
	workspace, _ := withProfileDiscovery(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	writeProfileConfig(t, path, `[profiles.go]
command = "profile-server"
args = ["--stdio"]
language_ids = ["go", "gomod"]
`)
	cfg, err := parseTrace([]string{"--workspace", workspace, "--config", path, "--profile", "go", "--server", "override", "--at", "main.go:1:1"})
	if err != nil || cfg.command != "override" || !reflect.DeepEqual([]string(cfg.args), []string{"--stdio"}) || cfg.languageID != "go" {
		t.Fatalf("ASSERT_PROFILE_TRACE_SERVER_OVERRIDE: cfg=%#v err=%v", cfg, err)
	}
	_, err = parseTrace([]string{"--workspace", workspace, "--at", "main.go:1:1"})
	if err == nil || !strings.Contains(err.Error(), "no provider selected") {
		t.Fatalf("ASSERT_PROFILE_SELECTION_REQUIRED: %v", err)
	}
}

func TestTraceExplicitServerUsesSharedConfigAdmission(t *testing.T) {
	workspace, _ := withProfileDiscovery(t)
	args := []string{"--workspace", workspace, "--server", "explicit", "--server-arg", "x", "--server-env", "A=1", "--language-id", "go", "--at", "main.go:1:1"}
	cfg, err := parseTrace(args)
	if err != nil || cfg.command != "explicit" || cfg.languageID != "go" || !reflect.DeepEqual([]string(cfg.args), []string{"x"}) || !reflect.DeepEqual([]string(cfg.env), []string{"A=1"}) {
		t.Fatalf("ASSERT_TRACE_EXPLICIT_SERVER_FIELDS: cfg=%#v err=%v", cfg, err)
	}
	// Unlike the legacy parser bypass, explicit --server does not bypass shared TOML admission.
	writeProfileConfig(t, filepath.Join(workspace, ".lsp-trace.toml"), "not valid toml")
	if _, err := parseTrace(args); err == nil || !strings.Contains(err.Error(), "workspace config") {
		t.Fatalf("ASSERT_TRACE_EXPLICIT_SERVER_CONFIG_ADMISSION: %v", err)
	}
}
