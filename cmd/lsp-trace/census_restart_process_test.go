package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"lsp-trace/census"
)

// One lazy, non-race peer build per package process; no fixture setup in helpers.
var restartBuild struct {
	sync.Once
	root, peer, cli string
	err             error
}

func TestMain(m *testing.M) {
	code := m.Run()
	if restartBuild.root != "" {
		if err := os.RemoveAll(restartBuild.root); err != nil {
			fmt.Fprintln(os.Stderr, "restart executable cleanup:", err)
			code = 1
		}
	}
	os.Exit(code)
}

func restartOfflineEnv() []string {
	var env []string
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch key {
		case "GORACE", "GOOS", "GOARCH", "MINIMAL_LIVE_GOPLS", "GOENV", "GOPROXY", "GOSUMDB", "GOTOOLCHAIN", "GOWORK", "GOTELEMETRY", "GOPACKAGESDRIVER", "GOFLAGS":
			continue
		}
		env = append(env, item)
	}
	return append(env, "GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOTELEMETRY=off", "GOPACKAGESDRIVER=off", "GOFLAGS=-mod=readonly")
}

func restartExecutables(t *testing.T) (string, string) {
	t.Helper()
	restartBuild.Do(func() {
		restartBuild.root, restartBuild.err = os.MkdirTemp("", "restart-executables-")
		if restartBuild.err != nil {
			return
		}
		goTool, err := exec.LookPath("go")
		if err != nil {
			restartBuild.err = err
			return
		}
		run := func(args ...string) ([]byte, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, goTool, args...)
			cmd.Env = restartOfflineEnv()
			raw, err := cmd.CombinedOutput()
			if err != nil {
				return nil, fmt.Errorf("offline Go %v: %w: %s", args, err, raw)
			}
			return raw, nil
		}
		raw, err := run("env", "GOEXE")
		if err != nil {
			restartBuild.err = err
			return
		}
		suffix := strings.TrimSpace(string(raw))
		if strings.ContainsAny(suffix, "/\\") {
			restartBuild.err = fmt.Errorf("invalid GOEXE %q", suffix)
			return
		}
		restartBuild.peer = filepath.Join(restartBuild.root, "peer"+suffix)
		if _, err = run("test", "-c", "-o", restartBuild.peer, "."); err != nil {
			restartBuild.err = err
			return
		}
		if configured, present := os.LookupEnv("MINIMAL_CLI_BINARY"); present {
			if !filepath.IsAbs(configured) {
				restartBuild.err = fmt.Errorf("MINIMAL_CLI_BINARY must be absolute: %q", configured)
				return
			}
			info, err := os.Stat(configured)
			if err != nil {
				restartBuild.err = fmt.Errorf("MINIMAL_CLI_BINARY: %w", err)
				return
			}
			if !info.Mode().IsRegular() {
				restartBuild.err = fmt.Errorf("MINIMAL_CLI_BINARY is not a regular file")
				return
			}
			restartBuild.cli = configured
		} else {
			restartBuild.cli = filepath.Join(restartBuild.root, "lsp-trace"+suffix)
			_, restartBuild.err = run("build", "-o", restartBuild.cli, ".")
		}
	})
	if restartBuild.err != nil {
		t.Fatal(restartBuild.err)
	}
	for _, path := range []string{restartBuild.peer, restartBuild.cli} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("restart executable path=%q sha256=%x bytes=%d", path, sha256.Sum256(raw), len(raw))
	}
	return restartBuild.peer, restartBuild.cli
}

// This guard intentionally uses the actual compiled CLI in separate processes.
func TestRestartProcessContract(t *testing.T) {
	peer, binary := restartExecutables(t)
	root := t.TempDir()
	scope, previous, store := filepath.Join(root, "source"), filepath.Join(root, "previous"), filepath.Join(root, "store")
	for _, p := range []string{scope, store} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(scope, "x.go"), []byte("package p\nfunc F() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	captureCommitFixture(t, scope)
	t.Setenv("RESTART_TEST_COUNTER", filepath.Join(root, "counter"))
	fixtureConfig(t, "artifact_store = "+strconv.Quote(store)+"\ndefault_profile = \"fixture\"\n[profiles.fixture]\ncommand = "+strconv.Quote(peer)+"\nargs = [\"-test.run=^TestRestartProviderPeer$\"]\n")
	invoke := func(args ...string) ([]byte, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = restartOfflineEnv()
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		if err != nil {
			t.Logf("CLI %v: %v %s", args, err, stderr.String())
		}
		return stdout.Bytes(), err
	}
	if _, err := invoke("census", "capture", scope, previous); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(previous, "capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	token := census.CaptureSnapshotToken(before)
	next := filepath.Join(t.TempDir(), "successor")
	raw, err := invoke("census", "restart", previous, next, "--request", "request-one", "--previous", token, "--authorize-fresh")
	if err != nil {
		t.Fatalf("P1/P2 fresh successor: %v", err)
	}
	var receipt census.RestartReceipt
	if err = json.Unmarshal(raw, &receipt); err != nil || receipt.Outcome != "completed" {
		t.Fatalf("P2 fresh terminal receipt: %s %v", raw, err)
	}
	recovered, err := invoke("census", "restart", "--recover", next, "--request", "request-one")
	if err != nil || !bytes.Equal(raw, recovered) {
		t.Fatalf("P3 exact recovery: %v\n%s\n%s", err, raw, recovered)
	}
	after, _ := os.ReadFile(filepath.Join(previous, "capture.json"))
	if !bytes.Equal(before, after) {
		t.Fatal("P4 predecessor changed")
	}
	if _, err = invoke("census", "restart", previous, filepath.Join(t.TempDir(), "conflict"), "--request", "request-one", "--previous", token, "--authorize-fresh"); err == nil {
		t.Fatal("P1 repeated request launched")
	}
	t.Log("P1 lineage/request admission PASS")
	t.Log("P2 fresh execution PASS")
	t.Log("P3 exact offline recovery PASS")
	t.Log("P4 predecessor immutable PASS")
}
