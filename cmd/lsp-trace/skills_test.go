package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Same controlled re-exec approach as inventory_work_test.go, but invoke main
// itself so the executable's routing and exit status are included. No provider.
func TestEmbeddedSkillProcessHelper(t *testing.T) {
	raw := os.Getenv("CONTROLLED_SKILL_ARGS")
	if raw == "" {
		return
	}
	var args []string
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		t.Fatal(err)
	}
	os.Args = append([]string{os.Args[0]}, args...)
	main()
}

type skillShortWriter struct{}

func (skillShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

type skillErrorWriter struct{}

func (skillErrorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestEmbeddedSkillCommand(t *testing.T) {
	const name = "lsp-trace-feature-inventory"
	source, err := os.ReadFile(filepath.Join("embedded-skills", name, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	t.Run("targeted-grouping-guidance", func(t *testing.T) {
		text := strings.Join(strings.Fields(string(source)), " ")
		for _, required := range []string{
			"`describe`, `review`, `group-propose`, or `group-review`",
			`"$BIN" inventory read "$DIR" '{"Grouping":true}'`,
			"This read returns a flattened View: use `Grouping.Task` and `Grouping.Candidate.ID`; `grouping.json` uses the same paths.",
			"Acquisition responses and `claim.json` wrap View: use `View.Grouping.Task` and `View.Grouping.Candidate.ID`.",
			"Do not acquire a claim merely to obtain pre-claim metadata",
			"all four Task fields", "does not bypass pending record work",
			"does not reopen approved grouping", "Changing target or acquisition mode",
			"current candidate ID", "native admission excludes only the current candidate author",
			"distinct from all contributors",
		} {
			if !strings.Contains(text, required) {
				t.Errorf("missing targeted grouping guidance: %s", required)
			}
		}
	})
	t.Run("workflow-grouping-envelope-guidance", func(t *testing.T) {
		body, err := os.ReadFile(filepath.Join("..", "..", "docs", "inventory-harness-workflow.md"))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(body)), " ")
		for _, required := range []string{
			`"$BIN" inventory read "$DIR" '{"Grouping":true}'`,
			"This read returns a flattened View: use `Grouping.Task` and `Grouping.Candidate.ID`; `grouping.json` uses the same paths.",
			"Acquisition responses and `claim.json` wrap View: use `View.Grouping.Task` and `View.Grouping.Candidate.ID`.",
			"all four Task fields", "Do not acquire a claim merely to obtain pre-claim metadata",
		} {
			if !strings.Contains(text, required) {
				t.Errorf("missing workflow grouping envelope guidance: %s", required)
			}
		}
	})
	t.Run("delivery-guidance", func(t *testing.T) {
		for _, text := range []string{"Read the claim bundle's `brief.md`", "set its `Packet.Page.After` directly", "Prefer the exact generated command in brief.md", "--request \"$REQUEST\" --out claim-001", "No Python decoder", "BundleError", "same worker/request/target", "saving the request before invocation remains your duty", "Twelve is an example", "deliver only their stable union", "Explicit pages default to two parts", "fresh no-selector", "nil versus empty", "precise-selection-v1", "with no count cap"} {
			if !bytes.Contains(source, []byte(text)) {
				t.Errorf("missing bounded delivery guidance: %s", text)
			}
		}
		if bytes.Contains(source, []byte("--size 1 --out")) || bytes.Contains(source, []byte(`"Size":1,`)) {
			t.Error("one-part example norm restored")
		}
	})
	t.Run("staged-grouping-guidance", func(t *testing.T) {
		// These are publication guards, not native enforcement of comprehension.
		text := strings.ReplaceAll(string(source), "\r\n", "\n")
		required := []string{
			`  fabricated Packet or an index subset. Follow the staged grouping procedure below
  and native grouping schema. Native grouping delivery is currently unpaginated;
  this does not require all input to remain simultaneously resident in context.`,
			`### Staged grouping reading

For group-propose and group-review, read ALL exact current native descriptions,
including complete invariants, questions and limitations. Bounded batches and
context continuations are permitted. Preserve complete original bytes immutably;
mechanical decoding and chunking are allowed, lossy selection is not. Delivery,
saving, decoding and digests do not establish semantic reading.

Record per-description coverage bound to the exact current reviewed candidate ID
and its description revision, plus grouping input revision, task and claim fence.
Mark not-read, partial or read truthfully, with original locators and unread ranges.
The working journal is an ordinary local artifact with no prescribed format, not a
new product ledger or framework; coverage recording is required, not a per-command
run log. Compact evidence-linked working notes are provisional agent-derived aids,
neither native nor accepted truth; they never replace initial full reading. Reopen
originals for consequential membership or boundary decisions and uncertainty.
Input revision changes invalidate affected coverage. Check native freshness;
notes and coverage never authorize bypassing a stale native task.

Continue the same exact existing claim with the same worker, request and fence
across context stops only while the native claim remains valid. Perform fresh
native checks under the existing recovery procedure; do not acquire another claim
or rotate identity to escape a context stop. Identity transfer requires an explicitly
documented native procedure, never an assumption. Retain coverage and precise unread
scope for continuation.

A fresh independent reviewer, distinct from all contributors, reads the COMPLETE
proposal and ALL current native grouping input in its own bounded batches, and
rechecks originals supporting groups. Author working notes cannot substitute for
that reading. Account for every candidate as assigned or unassigned; do not force
features or a group count. Native approval is not stakeholder truth.

If evidence, ownership or context limits prevent truthful continuation, retain the
claim and deliver exact bindings, coverage, unread scope and blocker for host
reconciliation. Never report partial reading as complete. This is a procedural
contract, not native enforcement of comprehension.

**Independence ceiling:**`,
			`Do not rely on another worker's comprehension. Same-worker staged grouping resumes
under the exact bindings and coverage procedure above, only while the native claim
remains valid; otherwise reread required evidence independently and reconcile the
claim under native recovery rules. No automatic acquisition.`,
		}
		valid := true
		for _, paragraph := range required {
			if !strings.Contains(text, paragraph) {
				t.Logf("missing coherent staged-grouping procedure: %s", paragraph)
				valid = false
			}
		}
		for _, obsolete := range []string{
			"Grouping is currently unpaginated; if it\n  cannot be consumed, stop with that precise limit.",
			"resume reading only with retained\ncontext, otherwise reread the required evidence independently.",
		} {
			if strings.Contains(text, obsolete) {
				t.Logf("obsolete staged-grouping restriction: %s", obsolete)
				valid = false
			}
		}
		if !valid {
			t.Fatal("staged-grouping publication contract incomplete or obsolete")
		}
	})
	t.Run("saved-packet-example", func(t *testing.T) { testSkillSavedPacketExample(t, source) })
	args := []string{"skills", "show", name}
	// Invalid configuration would fail if this route initialized ordinary CLI state.
	config := fixtureConfig(t, "not valid TOML = [")
	t.Run("exact-bytes", func(t *testing.T) {
		var out, stderr bytes.Buffer
		if code := run(args, &out, &stderr); code != 0 || stderr.Len() != 0 || !bytes.Equal(out.Bytes(), source) {
			t.Fatalf("embedded byte identity: code=%d stderr=%q equal=%v", code, &stderr, bytes.Equal(out.Bytes(), source))
		}
	})
	t.Run("invalid-arguments", func(t *testing.T) {
		for _, argv := range [][]string{{"skills"}, {"skills", "show"}, {"skills", "show", "unknown"}, {"skills", "show", "../" + name}, {"skills", "show", name, "extra"}, {"skills", "install", name}, {"skills", "--help", "extra"}} {
			var out, stderr bytes.Buffer
			if code := run(argv, &out, &stderr); code == 0 || out.Len() != 0 || stderr.Len() == 0 || (!strings.Contains(stderr.String(), "usage:") && !strings.Contains(stderr.String(), "unknown skill")) {
				t.Errorf("invalid args %q: code=%d out=%q stderr=%q", argv, code, &out, &stderr)
			}
		}
	})
	t.Run("help", func(t *testing.T) {
		for _, argv := range [][]string{{"--help"}, {"skills", "--help"}, {"skills", "-h"}} {
			var out, stderr bytes.Buffer
			if code := run(argv, &out, &stderr); code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "skills show "+name) {
				t.Errorf("discovery help %q: code=%d out=%q stderr=%q", argv, code, &out, &stderr)
			}
		}
	})
	t.Run("output-failure", func(t *testing.T) {
		for _, argv := range [][]string{args, {"skills", "--help"}} {
			for _, writer := range []io.Writer{skillErrorWriter{}, skillShortWriter{}} {
				var stderr bytes.Buffer
				if code := run(argv, writer, &stderr); code == 0 || !strings.Contains(stderr.String(), "skills: output failed:") {
					t.Errorf("output error hidden: code=%d stderr=%q", code, &stderr)
				}
			}
		}
	})
	t.Run("executable-unrelated-cwd-empty-path", func(t *testing.T) {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cwd := t.TempDir()
		decoy := filepath.Join(cwd, "embedded-skills", name, "SKILL.md")
		if err := os.MkdirAll(filepath.Dir(decoy), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(decoy, []byte("MUTABLE DECOY, NOT EMBEDDED"), 0600); err != nil {
			t.Fatal(err)
		}
		workspaceConfig := filepath.Join(cwd, ".lsp-trace.toml")
		if err := os.WriteFile(workspaceConfig, []byte("invalid workspace TOML = ["), 0600); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			args    []string
			success bool
		}{{args, true}, {[]string{"skills", "show", "unknown"}, false}} {
			encoded, _ := json.Marshal(tc.args)
			cmd := exec.Command(executable, "-test.run=^TestEmbeddedSkillProcessHelper$")
			cmd.Dir = cwd
			for _, entry := range os.Environ() {
				key, _, _ := strings.Cut(entry, "=")
				if !strings.EqualFold(key, "PATH") && !strings.EqualFold(key, "CONTROLLED_SKILL_ARGS") {
					cmd.Env = append(cmd.Env, entry)
				}
			}
			cmd.Env = append(cmd.Env, "PATH=", "CONTROLLED_SKILL_ARGS="+string(encoded))
			var out, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &stderr
			err := cmd.Run()
			if tc.success {
				if err != nil || stderr.Len() != 0 || !bytes.Equal(out.Bytes(), source) {
					t.Fatalf("executable payload: %v stderr=%q equal=%v", err, &stderr, bytes.Equal(out.Bytes(), source))
				}
			} else if err == nil || out.Len() != 0 || !strings.Contains(stderr.String(), "unknown skill") {
				t.Fatalf("executable unknown skill: %v out=%q stderr=%q", err, &out, &stderr)
			}
		}
		entries, err := os.ReadDir(cwd)
		if err != nil || len(entries) != 2 {
			t.Fatal("unexpected filesystem effects", entries, err)
		}
		raw, err := os.ReadFile(decoy)
		if err != nil || string(raw) != "MUTABLE DECOY, NOT EMBEDDED" {
			t.Fatal("decoy altered", err)
		}
	})
	raw, err := os.ReadFile(config)
	if err != nil || string(raw) != "not valid TOML = [" {
		t.Fatal("configuration altered", err)
	}
}
