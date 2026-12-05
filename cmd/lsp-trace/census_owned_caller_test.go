//go:build darwin && lsp_trace_controlled_describe_fixture

package main

// External-caller exercise: stdlib only. Public JSON/argv/stdin are the sole
// coordination interface. Provider injection lives in the separate server helper.
import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

type publicOwnerReply struct {
	Used, Limit, Packets                                  uint64
	Schema, Store, RunID, Head, Phase, Status, Capability string
	Admissions                                            int
	Operations                                            map[string][]string
	Enumeration                                           struct {
		Counts struct {
			Selected  int `json:"supported_unacquired"`
			Excluded  int `json:"excluded"`
			NotSource int `json:"unknown_extension_not_source"`
		}
		UnknownRemainder bool
	}
}
type publicTaskReply struct {
	Schema, RunID, TaskID, Role, Actor, Phase, Status, InputSHA256          string
	DeadlineUnixNano, RunDeadlineUnixNano, TaskIssuedNS, SemanticReservedNS int64
	Artifacts                                                               []struct {
		ID    string
		Bytes int
	}
	Contract struct {
		Operations               map[string][]string
		Example, Encoding, Rules string
	}
}
type publicCLI struct {
	t                        *testing.T
	source, store, exe, home string
	steps                    int
}

func newPublicCLI(t *testing.T) *publicCLI {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	c := &publicCLI{t: t, source: filepath.Join(base, "source"), store: filepath.Join(base, "store"), home: filepath.Join(base, "home")}
	c.exe, e = os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{c.source, c.store, c.home} {
		if e = os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	return c
}
func (c *publicCLI) call(argv []string, answer []byte, wantSuccess bool) []byte {
	c.t.Helper()
	if len(argv) < 3 {
		c.t.Fatal("MISSING_RETURNED_OPERATION", argv)
	}
	args := append([]string{"-test.run=^TestCensusOwnedProcess$", "-test.timeout=60s", "--", "census-owned-process-v1", c.source}, argv...)
	cmd := exec.Command(c.exe, args...)
	cmd.Dir = c.source
	if argv[2] == "durable" {
		cmd.Dir = "/"
	}
	cmd.Env = []string{"HOME=" + c.home, "PATH=" + os.Getenv("PATH"), "TMPDIR=" + os.Getenv("TMPDIR"), "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOTELEMETRY=off"}
	cmd.Stdin = bytes.NewReader(answer)
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	e := cmd.Run()
	c.steps++
	answerDigest := sha256.Sum256(answer)
	trace, _ := json.Marshal(struct {
		Step, PID                int
		Argv                     []string
		WorkingDirectory         string
		StdinBase64, StdinSHA256 string
		Stdout, Stderr           string
		Success                  bool
	}{c.steps, cmd.Process.Pid, argv, cmd.Dir, base64.StdEncoding.EncodeToString(answer), "sha256:" + hex.EncodeToString(answerDigest[:]), out.String(), diag.String(), e == nil})
	c.t.Log("PUBLIC_CALL " + string(trace))
	if (e == nil) != wantSuccess {
		c.t.Fatalf("command outcome err=%v out=%s diagnostic=%s", e, out.String(), diag.String())
	}
	return out.Bytes()
}
func (c *publicCLI) start(extra ...string) publicOwnerReply {
	argv := append([]string{"lsp-trace", "census", ".", "--publication-root", c.store}, extra...)
	var v publicOwnerReply
	if json.Unmarshal(c.call(argv, nil, true), &v) != nil {
		c.t.Fatal("start JSON")
	}
	return v
}
func (c *publicCLI) acquire(v publicOwnerReply) publicOwnerReply {
	var next publicOwnerReply
	if json.Unmarshal(c.call(v.Operations["acquire"], nil, true), &next) != nil {
		c.t.Fatal("acquire JSON")
	}
	return next
}
func (c *publicCLI) task(argv []string, answer []byte) publicTaskReply {
	var task publicTaskReply
	if json.Unmarshal(c.call(argv, answer, true), &task) != nil {
		c.t.Fatal("task JSON")
	}
	if task.Schema != "lsp-trace.durable-inventory-task.v3" || task.RunDeadlineUnixNano != 0 || task.DeadlineUnixNano-task.TaskIssuedNS != 600000000000 {
		c.t.Fatal("task lease contract", task)
	}
	return task
}
func (c *publicCLI) input(task publicTaskReply) []byte {
	var all []byte
	for len(all) < task.Artifacts[0].Bytes {
		argv := append([]string(nil), task.Contract.Operations["read"]...)
		argv[7] = strconv.Itoa(len(all))
		var page struct {
			Data          string
			Offset, Total int
		}
		if json.Unmarshal(c.call(argv, nil, true), &page) != nil {
			c.t.Fatal("read JSON")
		}
		raw, e := base64.StdEncoding.DecodeString(page.Data)
		if e != nil || len(raw) == 0 || page.Offset != len(all) || page.Total != task.Artifacts[0].Bytes {
			c.t.Fatal("read continuity")
		}
		all = append(all, raw...)
	}
	digest := sha256.Sum256(all)
	if "sha256:"+hex.EncodeToString(digest[:]) != task.InputSHA256 {
		c.t.Fatal("PUBLIC_INPUT_DIGEST")
	}
	return all
}

// New public invocations no longer enter the fixed-17 seal protocol. Its
// publication and refusal controls live at the applicationinventory owner.
func TestOrdinaryReviewedInventoryV3(t *testing.T) {
	// Only this controlled fixture needs bounded path amplification. Never
	// redirect TMPDIR, shorten caller paths, or reuse an existing workspace.
	const parent = "/private/tmp"
	canonical, err := filepath.EvalSymlinks(parent)
	if err != nil || canonical != parent {
		t.Fatalf("reviewed fixture parent not canonical: %v", err)
	}
	info, err := os.Lstat(parent)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSticky == 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
		t.Fatal("reviewed fixture requires root-owned sticky Darwin temp directory")
	}
	root, err := os.MkdirTemp(parent, "rv3-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	info, err = os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		t.Fatal("invalid private reviewed fixture directory")
	}
	run := filepath.Join(root, "run")
	// Opt-in diagnostic, never a second launch in the ordinary workflow.
	// Preserve the original t.TempDir layout to exercise actual path costs.
	// A generic refusal is deliberately a failure, not a passing budget test.
	probe := os.Getenv("LSP_TRACE_REVIEWED_V3_LONG_ROOT_PROBE") == "1"
	if probe {
		run = filepath.Join(t.TempDir(), "run")
		t.Logf("long-root probe: RUN path bytes=%d; budget cause requires independent evidence", len(run))
	}
	// Obtain setup-go's offline module cache before the runner isolates HOME.
	cache, err := exec.Command("go", "env", "-json", "GOMODCACHE", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	var paths struct{ GOMODCACHE, GOCACHE string }
	if err := json.Unmarshal(cache, &paths); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "../../qualification/ordinary-public-reader/single-profile.sh", "--reviewed-v3")
	cmd.Env = append(os.Environ(), "RUN="+run, "GOMODCACHE="+paths.GOMODCACHE, "GOCACHE="+paths.GOCACHE)
	output, err := cmd.CombinedOutput()
	if probe && err == nil {
		t.Fatal("long-root probe: expected refusal did not occur")
	}
	if err != nil || !reviewedFixturePassed(output) {
		t.Fatalf("reviewed inventory fixture: %v\n%s", err, output)
	}
	t.Log("fresh mixed public review: sandbox verified standalone inventory v3")
}

func reviewedFixturePassed(output []byte) bool {
	for _, line := range strings.Split(string(output), "\n") {
		if line == "PASS fresh reviewed v3: standalone copy verified" {
			return true
		}
	}
	return false
}

func TestReviewedFixtureSkipIsNotPass(t *testing.T) {
	// This real legacy fixture exits successfully without running its body when
	// no historical binary is configured. Process success alone is insufficient.
	cmd := exec.Command("/usr/bin/python3", "-B", "../../qualification/ordinary-public-reader/test_single_profile.py", "SingleProfile.test_review_old_ordinary_run")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	output, err := cmd.CombinedOutput()
	if err != nil || !bytes.Contains(output, []byte("skipped=1")) || reviewedFixturePassed(output) {
		t.Fatalf("expected a successful but unqualified skip: %v\n%s", err, output)
	}
	if reviewedFixturePassed([]byte("Ran 0 tests\nOK\n")) {
		t.Fatal("empty Python suite accepted as reviewed inventory")
	}
}

func TestCensusOwnedExpiredTask(t *testing.T) {
	c := newPublicCLI(t)
	v := c.acquire(c.acquire(c.start("--semantic-window", "1s")))
	var task publicTaskReply
	if json.Unmarshal(c.call(v.Operations["seal"], nil, true), &task) != nil || task.DeadlineUnixNano-task.TaskIssuedNS != int64(time.Second) || task.RunDeadlineUnixNano != 0 {
		t.Fatal("frozen custom policy", task)
	}
	time.Sleep(max(time.Until(time.Unix(0, task.DeadlineUnixNano))+20*time.Millisecond, 0))
	c.call(task.Contract.Operations["submit"], []byte(task.Contract.Example), false)
	var expired publicTaskReply
	if json.Unmarshal(c.call(task.Contract.Operations["current_task"], nil, true), &expired) != nil || expired.Status != "EXPIRED" || expired.TaskID != task.TaskID || expired.DeadlineUnixNano != task.DeadlineUnixNano || expired.Contract.Operations["submit"] != nil {
		t.Fatal("EXPIRED_TASK_RENEWED", expired)
	}
}

func TestCensusOwnedDefaultStore(t *testing.T) {
	c := newPublicCLI(t)
	var v publicOwnerReply
	if json.Unmarshal(c.call([]string{"lsp-trace", "census", "."}, nil, true), &v) != nil || !strings.HasPrefix(v.Store, c.home+string(os.PathSeparator)) {
		t.Fatal("default store escaped controlled home", v)
	}
	c.home = t.TempDir() // a fresh caller has a different HOME and working directory
	c.call(v.Operations["status"], nil, true)
}

func TestCensusOwnedTooManyMembers(t *testing.T) {
	c := newPublicCLI(t)
	extra := c.source + "-extra"
	if e := os.Rename(c.source, extra); e != nil {
		t.Fatal(e)
	}
	c.source = extra
	v := c.start()
	if v.Enumeration.Counts.Selected != 18 || v.Capability != "UNSUPPORTED_SCOPE_OR_PROFILE" || v.Operations["acquire"] != nil {
		t.Fatal("POPULATION_TRUNCATED_TO_17", v)
	}
}

func TestCensusOwnedUnsupportedPopulation(t *testing.T) {
	c := newPublicCLI(t)
	v := c.start("--exclude", "query-17.go")
	if v.Enumeration.Counts.Selected != 16 || v.Enumeration.Counts.Excluded != 1 || v.Capability != "UNSUPPORTED_SCOPE_OR_PROFILE" || v.Operations["acquire"] != nil {
		t.Fatal("SILENT_SCOPE_REDUCTION", v)
	}
	c.call(v.Operations["status"], nil, true)
}
func TestCensusOwnedWrongActor(t *testing.T) {
	c := newPublicCLI(t)
	v := c.acquire(c.acquire(c.start()))
	task := c.task(v.Operations["seal"], nil)
	for task.Phase == "Describe" {
		c.input(task)
		task = c.task(task.Contract.Operations["submit"], []byte(task.Contract.Example))
	}
	input := c.input(task)
	var catalog struct{ Revision string }
	if json.Unmarshal(input, &catalog) != nil {
		t.Fatal("catalog")
	}
	var answer map[string]any
	if json.Unmarshal([]byte(task.Contract.Example), &answer) != nil {
		t.Fatal("decision grammar")
	}
	answer["predecessor"] = catalog.Revision
	answer["actor"] = "wrong-actor"
	raw, _ := json.Marshal(answer)
	c.call(task.Contract.Operations["submit"], raw, false)
	spent := c.task(task.Contract.Operations["current_task"], nil)
	if spent.Status != "UNCERTAIN_SPENT" || spent.TaskID != task.TaskID {
		t.Fatal("WRONG_ACTOR_NOT_SPENT", spent)
	}
	c.call(task.Contract.Operations["submit"], raw, false)
}

func TestCensusOwnedCorruptOrMissing(t *testing.T) {
	for _, missing := range []bool{false, true} {
		name := "corrupt"
		if missing {
			name = "missing"
		}
		t.Run(name, func(t *testing.T) {
			c := newPublicCLI(t)
			v := c.acquire(c.start())
			files, e := filepath.Glob(filepath.Join(v.Store, "inventory-evidence-*.json"))
			if e != nil || len(files) != 1 {
				t.Fatal(files, e)
			}
			// Fault injection, not a public caller translation or supported mutation.
			if missing {
				e = os.Remove(files[0])
			} else {
				e = os.WriteFile(files[0], []byte("{}"), 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			c.call(v.Operations["acquire"], nil, false)
		})
	}
}
