//go:build darwin || linux

package inventorysuccessor_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"lsp-trace/internal/programcadmission"
	"os"
	"path/filepath"
	"regexp"
	"runtime/trace"
	"strings"
	"testing"
)

type traceCorrectedDuplicateShort struct{}

func (traceCorrectedDuplicateShort) Write([]byte) (int, error) { return 0, io.ErrShortWrite }

// No old test/fixture, provider, reserve, trace.Start or trace.Stop is invoked.
func TestTraceCorrectedDuplicatePure(t *testing.T) {
	if trace.IsEnabled() {
		t.Fatal("ASSERT_CORRECTEDDUPLICATE_PURE_DISABLED")
	}
	t.Run("DefaultOff", func(t *testing.T) {
		t.Setenv("LSP_TRACE_CORRECTEDDUPLICATE_ENABLE", "")
		if !t.Run("Wrapper", TestConfigurationV3RuntimeTraceCorrectedDuplicate) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_DEFAULT_OFF refused")
		}
		if trace.IsEnabled() {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_DEFAULT_OFF tracing")
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_DEFAULT_OFF PASS")
	})
	t.Run("Allowance", func(t *testing.T) {
		if len(traceCorrectedDuplicateCases) != 1 || strings.Join(traceCorrectedDuplicateCases[:], ",") != "provider-C-composed-duplicates" || traceCorrectedDuplicatePhase != "runtime-trace-correctedduplicate-21" || traceCorrectedDuplicateBase != "/Users/schwa/.local/state/lsp-trace-evidence/seven-configuration-campaign-v3-20261112-01/runtime-trace-correctedduplicate-21" {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_ALLOWANCE exact1")
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_ALLOWANCE PASS")
	})
	t.Run("SourceFrame", func(t *testing.T) {
		pre := traceCorrectedDuplicatePurePreflight()
		if !traceCorrectedDuplicateSourceFrameValid(pre) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SOURCE_FRAME valid")
		}
		for _, bad := range [][]byte{nil, []byte(`{}`), []byte(`{"source_frame":[]}`), []byte(strings.Replace(string(pre), "5293bca9", "00000000", 1)), []byte(strings.Replace(string(pre), "dad4edd1", "00000000", 1)), []byte(strings.Replace(string(pre), "typed_boundary.go", "old_boundary.go", 1))} {
			if traceCorrectedDuplicateSourceFrameValid(bad) {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SOURCE_FRAME missing-or-stale")
			}
		}
		var frame struct {
			SourceFrame []struct {
				Path string `json:"path"`
				SHA  string `json:"sha256"`
			} `json:"source_frame"`
		}
		if json.Unmarshal(pre, &frame) != nil || len(frame.SourceFrame) != 16 {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SOURCE_FRAME fixture")
		}
		for _, binding := range frame.SourceFrame {
			for _, bad := range []string{strings.Replace(string(pre), binding.SHA, strings.Repeat("0", 64), 1), strings.Replace(string(pre), binding.Path, "missing/"+binding.Path, 1)} {
				if traceCorrectedDuplicateSourceFrameValid([]byte(bad)) {
					t.Fatal("ASSERT_CORRECTEDDUPLICATE_SOURCE_FRAME mandatory05and09", binding.Path)
				}
			}
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_SOURCE_FRAME PASS")
	})
	t.Run("Selection", func(t *testing.T) {
		for _, id := range traceCorrectedDuplicateCases {
			run := traceCorrectedDuplicateRun(id)
			args := []string{"-test.run=" + run, "-test.count=1", "-test.timeout=30s", "-test.v=true"}
			if !traceCorrectedDuplicateSelection(id, run, traceCorrectedDuplicateLedger, traceCorrectedDuplicatePhase, args) {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION valid")
			}
			for _, bad := range []string{traceCorrectedDuplicateOldLedger, traceTwoLedger, "", traceCorrectedDuplicateLedger + "/../preparations.jsonl"} {
				if traceCorrectedDuplicateSelection(id, run, bad, traceCorrectedDuplicatePhase, args) {
					t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION oldpath")
				}
			}
			if traceCorrectedDuplicateSelection(id, run+"|.*", traceCorrectedDuplicateLedger, traceCorrectedDuplicatePhase, args) || traceCorrectedDuplicateSelection(id, run, traceCorrectedDuplicateLedger, "old-phase", args) || traceCorrectedDuplicateSelection(id, run, traceCorrectedDuplicateLedger, traceCorrectedDuplicatePhase, append(args, "-test.trace=x")) {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION exact")
			}
			parts := strings.Split(run, "/")
			if len(parts) != 2 || !regexp.MustCompile(parts[0]).MatchString("TestConfigurationV3RuntimeTraceCorrectedDuplicate") {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION parent")
			}
			matches := 0
			for _, other := range append(traceCorrectedDuplicateCases[:], "provider-R-empty", "provider-C-unavailable", "provider-C-empty-extra") {
				if regexp.MustCompile(parts[1]).MatchString(other) {
					matches++
					if other != id {
						t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION sibling")
					}
				}
			}
			if matches != 1 {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION count")
			}
		}
		for _, bad := range []string{"", "provider-R-empty", "provider-C-empty", "provider-mixed-CR-C-unavailable", "provider-mixed-RD-R-unavailable", "provider-C-empty-extra", "../provider-C-empty", "provider-C-empty|.*"} {
			if traceCorrectedDuplicateCase(bad) {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION whitelist")
			}
		}
		raw, _ := json.Marshal(map[string]string{"run": traceCorrectedDuplicatePhase, "case": traceCorrectedDuplicateCases[0], "event": "CONTROLLED_PREPARATION_ATTEMPT"})
		if !traceCorrectedDuplicateLedgerValid(nil, traceCorrectedDuplicateCases[0]) || traceCorrectedDuplicateLedgerValid(append(raw, '\n'), traceCorrectedDuplicateCases[0]) || traceCorrectedDuplicateLedgerValid(raw, traceCorrectedDuplicateCases[0]) || traceCorrectedDuplicateLedgerValid(append(append(raw, '\n'), raw...), traceCorrectedDuplicateCases[0]) || traceCorrectedDuplicateLedgerValid([]byte("bad"), traceCorrectedDuplicateCases[0]) || traceCorrectedDuplicateLedgerValid([]byte(" "), traceCorrectedDuplicateCases[0]) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SELECTION ledger")
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_SELECTION PASS")
	})
	t.Run("Cap", func(t *testing.T) {
		var b bytes.Buffer
		w := &traceCorrectedDuplicateWriter{dst: &b, limit: 3}
		if n, e := w.Write([]byte("abc")); n != 3 || e != nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP equality")
		}
		if n, e := w.Write([]byte("x")); n != 0 || e != errTraceCorrectedDuplicateCap {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP overflow")
		}
		if n, e := w.Write([]byte("x")); n != 0 || e == nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP sticky")
		}
		if b.String() != "abc" || !w.overflowed() {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP persistence")
		}
		b.Reset()
		w = &traceCorrectedDuplicateWriter{dst: &b, limit: 3}
		if n, e := w.Write([]byte("abcde")); n != 3 || e != errTraceCorrectedDuplicateCap || b.Len() != 3 {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP partial")
		}
		w = &traceCorrectedDuplicateWriter{dst: traceCorrectedDuplicateShort{}, limit: 3}
		if _, e := w.Write([]byte("x")); e == nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP short")
		}
		if _, bad := w.state(); !bad || w.overflowed() {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP failure")
		}
		w = &traceCorrectedDuplicateWriter{dst: &b, limit: -1}
		if _, e := w.Write(nil); e != errTraceCorrectedDuplicateIO {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP invalid")
		}
		if traceCorrectedDuplicateCap != 8<<20 || len(traceCorrectedDuplicateCases)*int(traceCorrectedDuplicateCap) != 8<<20 {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_CAP aggregate")
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_CAP PASS")
	})
	t.Run("Slots", func(t *testing.T) {
		dir := t.TempDir()
		if os.Chmod(dir, 0700) != nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS setup")
		}
		for _, id := range traceCorrectedDuplicateCases {
			if traceCorrectedDuplicateClaim(dir, id) != nil {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS fresh")
			}
			if traceCorrectedDuplicateClaim(dir, id) == nil {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS duplicate")
			}
		}
		if traceCorrectedDuplicateClaim(dir, "provider-R-empty") == nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS third")
		}
		other := t.TempDir()
		_ = os.Chmod(other, 0700)
		traceCorrectedDuplicateStop(other)
		if traceCorrectedDuplicateClaim(other, traceCorrectedDuplicateCases[0]) == nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS stopped")
		}
		other = t.TempDir()
		_ = os.Chmod(other, 0700)
		if os.WriteFile(filepath.Join(other, "unknown.used"), nil, 0600) != nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS setup")
		}
		if traceCorrectedDuplicateClaim(other, traceCorrectedDuplicateCases[0]) == nil {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_SLOTS foreign")
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_SLOTS PASS")
	})
	t.Run("Release", func(t *testing.T) {
		pre := traceCorrectedDuplicatePurePreflight()
		q := traceCorrectedDuplicateRelease{Phase: traceCorrectedDuplicatePhase, PreflightSHA: traceCorrectedDuplicateSHA(pre), AllowNative: true, Cases: append([]string(nil), traceCorrectedDuplicateCases[:]...), MaxAttempts: 1, TraceCap: traceCorrectedDuplicateCap, TraceTotal: traceCorrectedDuplicateCap, Expires: 1100}
		if !traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE valid")
		}
		for _, bad := range [][]string{nil, {"provider-C-composed-duplicates", "provider-C-empty"}, {"provider-C-empty"}} {
			q.Cases = bad
			if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
				t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE exact-case")
			}
		}
		q.Cases = append([]string(nil), traceCorrectedDuplicateCases[:]...)
		q.MaxAttempts = 2
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE ceiling")
		}
		q.MaxAttempts = 1
		q.TraceTotal = 40 << 20
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE aggregate")
		}
		q.TraceTotal = 8 << 20
		q.Phase = "runtime-trace-five-04"
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE oldphase")
		}
		q.Phase = traceCorrectedDuplicatePhase
		q.AllowNative = false
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE missing")
		}
		q.AllowNative = true
		q.Expires = 1000
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE expired")
		}
		q.Expires = 2801
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE retention")
		}
		q.Expires = 1100
		q.TraceCap++
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE cap")
		}
		q.TraceCap--
		if traceCorrectedDuplicateReleaseValid(q, []byte("different"), 1000) {
			t.Fatal("ASSERT_CORRECTEDDUPLICATE_RELEASE source")
		}
		t.Log("ASSERT_CORRECTEDDUPLICATE_RELEASE PASS")
	})
	if trace.IsEnabled() {
		t.Fatal("ASSERT_CORRECTEDDUPLICATE_PURE_DISABLED")
	}
}

// Current accepted frame only: phase14 supersedes the unavailable old baseline;
// this is not recovered history, byte equivalence, or renewed release authority.
func traceCorrectedDuplicatePurePreflight() []byte {
	return []byte(`{"source_frame":[{"path":"internal/inventorysuccessor/private_managed_input_operation_v2.go","sha256":"650f79f91b5ccef3194937cdb57aa4ffdceea84027c85ca3b9b1309b5c0f7eba"},{"path":"internal/referencegrouping/input.go","sha256":"36f784ae1465eb2477799c610fa6e95226e5f5b40fe2d596984a9c19e912d316"},{"path":"internal/inventorytracediag/trace.go","sha256":"0c6fd9cfddf9576a758d08ab62494c039b95bcce8acdea6847d36bd876cb3613"},{"path":"internal/programcadmission/typed_boundary.go","sha256":"5293bca9a78339c7a371cd34970c7da26dfe0088ac5260c94cb2b2861b41a4bb"},{"path":"internal/programcadmission/empty_admission_clone_regression_test.go","sha256":"dad4edd1d508beb6fb533c313ab9268270ffa53f68b50e2313b85aa67a9b7f23"},{"path":"internal/referencegrouping/empty_calls_predecessors_pure_test.go","sha256":"961d30c5afcdebd4885a7f076f057a8622795682e19e329c83d50069baa43478"},{"path":"internal/referencegrouping/empty_calls_native_codec_pure_test.go","sha256":"f43aaa6f6381e7d4155251577b4c6ddd9b4378c7454099cb69adeb028477912e"},{"path":"internal/inventorysuccessor/duplicate_calls_assembly_pure_test.go","sha256":"072eebe3e282f24236c121e15eb7fbd9aa85707a468a85dbcfeecd7c9beb094a"},{"path":"internal/inventorytracediag/phase14_test.go","sha256":"5cf132be68a897f637a6c3534543fbf58e66c54bfbe464896f8f3e953fd08bfc"},{"path":"internal/programcadmission/leiden_projection.go","sha256":"58fe6b796c6541723cf64f7d246b895449bb2974a7e151cbbd6f2553ab921ee1"},{"path":"internal/programcadmission/private_binding_budget.go","sha256":"fc3d091e6ce07b8896abab51067b2fcad15e4374094cbd28f77ad5901589cfd8"},{"path":"internal/programcadmission/private_binding_budget_test.go","sha256":"b7e4dae5d6a31971fe069036b86270336dd68ae7c64e1a24b98519300201c865"},{"path":"internal/inventorysuccessor/sealed_binding_budget_18_pure_test.go","sha256":"18cc95541c0d717874df238bd2b1809871b790f842d190488e29c775076f3a75"},{"path":"internal/inventorysuccessor/application_inventory_v3_configuration_external_test.go","sha256":"76bf3fc9142309665287702d46ca015c79d4266ec543fd2be0ad7982f44ce4e3"},{"path":"internal/inventorysuccessor/application_inventory_v3_configuration_responder_external_test.go","sha256":"dad5a60f35373681d97d693d69f91b230089a02b6123b5aaf3dead880e2ef086"},{"path":"internal/inventorysuccessor/application_inventory_v3_duplicate_literal_pure_external_test.go","sha256":"e136357f229ab23d00e74d290138584bd16fe324f28447b90e10c5e1548882fe"}],"diagnostic_codes":["COMPOSITE_BINDING_BOUND_REFUSED","COMPOSITE_BINDING_JSON_REFUSED","NATIVE_PREDECESSOR_COUNT_REFUSED","NATIVE_PREDECESSOR_BYTES_REFUSED","NATIVE_AGGREGATE_BOUND_REFUSED"]}`)
}

// Frozen frame and canonical behavior only; arbitrary future HEAD is not required
// to reproduce a retired campaign. The opt-in controller still refuses source
// substitution through the separately exercised pre-effect guard below.
func TestTraceCorrectedDuplicateCurrent20(t *testing.T) {
	t.Run("Canonical", func(t *testing.T) {
		t.Log("PROCEDURE ASSERT_PHASE21_CANONICAL: helper accepts exactly two unique nonempty CALLS; rejects four, duplicate and empty")
		typed := programcadmission.TypedInput{Occurrences: []programcadmission.TypedOccurrence{{Kind: programcadmission.TypedCalls, Identity: "one"}, {Kind: programcadmission.TypedCalls, Identity: "two"}}}
		if err := configurationDuplicateCanonicalV3(typed); err != nil {
			t.Fatal("ASSERT_PHASE21_CANONICAL FAIL valid", err)
		}
		for _, kind := range []string{"four", "duplicate", "empty"} {
			bad := typed
			bad.Occurrences = append([]programcadmission.TypedOccurrence(nil), typed.Occurrences...)
			switch kind {
			case "four":
				a, b := bad.Occurrences[0], bad.Occurrences[1]
				a.Identity = "three"
				b.Identity = "four"
				bad.Occurrences = append(bad.Occurrences, a, b)
			case "duplicate":
				bad.Occurrences[1].Identity = "one"
			case "empty":
				bad.Occurrences[0].Identity = ""
			}
			if configurationDuplicateCanonicalV3(bad) == nil {
				t.Fatal("ASSERT_PHASE21_CANONICAL FAIL", kind)
			}
		}
		t.Log("ASSERT_PHASE21_CANONICAL PASS")
	})
	t.Run("SourceFrameReconciliation", func(t *testing.T) {
		t.Log("PROCEDURE ASSERT_PHASE21_FRAME_RECONCILIATION: both tables agree; each mandatory path refuses missing, duplicate, and wrong hash")
		pre := traceCorrectedDuplicatePurePreflight()
		if !traceCorrectedDuplicateSourceFrameValid(pre) {
			t.Fatal("ASSERT_PHASE21_FRAME_RECONCILIATION FAIL table divergence")
		}
		var p struct {
			SourceFrame []struct {
				Path string `json:"path"`
				SHA  string `json:"sha256"`
			} `json:"source_frame"`
			DiagnosticCodes []string `json:"diagnostic_codes"`
		}
		if err := json.Unmarshal(pre, &p); err != nil || len(p.SourceFrame) != 16 {
			t.Fatal("ASSERT_PHASE21_FRAME_RECONCILIATION FAIL fixture")
		}
		for i, entry := range p.SourceFrame {
			for _, kind := range []string{"missing", "duplicate", "wrong-hash"} {
				t.Run(entry.Path+"/"+kind, func(t *testing.T) {
					bad := p
					bad.SourceFrame = append(p.SourceFrame[:0:0], p.SourceFrame...)
					switch kind {
					case "missing":
						bad.SourceFrame = append(bad.SourceFrame[:i], bad.SourceFrame[i+1:]...)
					case "duplicate":
						bad.SourceFrame = append(bad.SourceFrame, entry)
					case "wrong-hash":
						bad.SourceFrame[i].SHA = strings.Repeat("0", 64)
					}
					raw, err := json.Marshal(bad)
					if err != nil || traceCorrectedDuplicateSourceFrameValid(raw) {
						t.Fatal("ASSERT_PHASE21_FRAME_RECONCILIATION FAIL", kind, entry.Path)
					}
					t.Log("ASSERT_PHASE21_FRAME_RECONCILIATION PASS", kind, entry.Path)
				})
			}
		}
		// Synthetic historical pins only: no historical preflight or release is read.
		old := []byte(strings.NewReplacer(
			"650f79f91b5ccef3194937cdb57aa4ffdceea84027c85ca3b9b1309b5c0f7eba", "a922f7411d2d22e3e26b8b43b808009decbf413a8ddd0ca1fe40ae9c33bbb29d",
			"5cf132be68a897f637a6c3534543fbf58e66c54bfbe464896f8f3e953fd08bfc", "1b4e9d4f8a4b8f7298f609f6fb84c19bb470621388fb4dc99ba21f1d369b83ed",
		).Replace(string(pre)))
		if bytes.Equal(old, pre) || traceCorrectedDuplicateSourceFrameValid(old) {
			t.Fatal("ASSERT_PHASE21_OLD_RELEASE FAIL old frame")
		}
		q := traceCorrectedDuplicateRelease{Phase: traceCorrectedDuplicatePhase, PreflightSHA: traceCorrectedDuplicateSHA(old), AllowNative: true, Cases: append([]string(nil), traceCorrectedDuplicateCases[:]...), MaxAttempts: 1, TraceCap: traceCorrectedDuplicateCap, TraceTotal: traceCorrectedDuplicateCap, Expires: 1600}
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_PHASE21_OLD_RELEASE FAIL old hash accepted")
		}
		q.PreflightSHA = traceCorrectedDuplicateSHA(pre)
		if !traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_PHASE21_OLD_RELEASE FAIL current hash refused")
		}
		t.Log("ASSERT_PHASE21_OLD_RELEASE PASS")
	})
	t.Run("Release600", func(t *testing.T) {
		t.Log("PROCEDURE ASSERT_PHASE21_RELEASE600: equality600 accepts and601 refuses")
		pre := traceCorrectedDuplicatePurePreflight()
		q := traceCorrectedDuplicateRelease{Phase: traceCorrectedDuplicatePhase, PreflightSHA: traceCorrectedDuplicateSHA(pre), AllowNative: true, Cases: []string{"provider-C-composed-duplicates"}, MaxAttempts: 1, TraceCap: 8388608, TraceTotal: 8388608, Expires: 1600}
		if !traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_PHASE21_RELEASE600 FAIL equality")
		}
		q.Expires = 1601
		if traceCorrectedDuplicateReleaseValid(q, pre, 1000) {
			t.Fatal("ASSERT_PHASE21_RELEASE600 FAIL601")
		}
		t.Log("ASSERT_PHASE21_RELEASE600 PASS")
	})
}

// Independent standard SHA-256 vectors, not hashes computed from reader output.
// These tiny fixtures are matcher evidence, never a campaign source frame.
func traceCorrectedDuplicateFixturePins() map[string]string {
	return map[string]string{
		"internal/fixture/a.go": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"internal/fixture/b.go": "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
	}
}

func TestTraceCorrectedDuplicateSourceReader(t *testing.T) {
	root := t.TempDir()
	pkg := filepath.Join(root, "internal", "fixture")
	if err := os.MkdirAll(pkg, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(pkg)
	name := filepath.Join(pkg, "a.go")
	if err := os.WriteFile(name, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := traceCorrectedDuplicateReadSource("internal/fixture/a.go", 3)
	if err != nil || string(raw) != "abc" {
		t.Fatal("ASSERT_PHASE21_SOURCE_READER FAIL equality", err)
	}
	if _, err = traceCorrectedDuplicateReadSource("internal/fixture/a.go", 2); err == nil {
		t.Fatal("ASSERT_PHASE21_SOURCE_READER FAIL overflow")
	}
	if _, err = traceCorrectedDuplicateReadSource("internal/fixture/missing.go", 3); err == nil {
		t.Fatal("ASSERT_PHASE21_SOURCE_READER FAIL missing")
	}
	if _, err = traceCorrectedDuplicateReadSource("internal/fixture", 3); err == nil {
		t.Fatal("ASSERT_PHASE21_SOURCE_READER FAIL directory")
	}
	if err = os.Symlink(name, filepath.Join(pkg, "link.go")); err != nil {
		t.Fatal(err)
	}
	if _, err = traceCorrectedDuplicateReadSource("internal/fixture/link.go", 3); err == nil {
		t.Fatal("ASSERT_PHASE21_SOURCE_READER FAIL symlink")
	}
	t.Log("ASSERT_PHASE21_SOURCE_READER PASS")
}

// A deliberately tiny structural wiring contract, not a whole-file source pin:
// the only enabled path enters the guarded continuation before release/effects.
// Behavioral rejection is exercised with spies below, never this native body.
func TestTraceCorrectedDuplicateControllerSourceGate(t *testing.T) {
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, "application_inventory_v3_runtime_trace_correctedduplicate_external_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "TestConfigurationV3RuntimeTraceCorrectedDuplicate" {
			if err := format.Node(&got, fs, fn); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := `func TestConfigurationV3RuntimeTraceCorrectedDuplicate(t *testing.T) {
	if os.Getenv("LSP_TRACE_CORRECTEDDUPLICATE_ENABLE") != "PARENT_RELEASED_PHASE21" {
		t.Skip("TRACE_CORRECTEDDUPLICATE_OFF")
	}
	if !traceCorrectedDuplicateCampaign(traceCorrectedDuplicateReadSource, func() {
		traceCorrectedDuplicateRunReleased(t)
	}) {
		t.Fatal("TRACE_CORRECTEDDUPLICATE_CURRENT_SOURCES_REFUSED")
	}
}`
	if got.String() != want {
		t.Fatal("ASSERT_PHASE21_CONTROLLER_GATE FAIL unguarded controller wiring")
	}
	t.Log("ASSERT_PHASE21_CONTROLLER_GATE PASS")
}

func TestTraceCorrectedDuplicateSourceGuard(t *testing.T) {
	for _, kind := range []string{"matching", "changed-first", "changed-last", "missing", "read-error", "wrong-source", "oversize"} {
		t.Run(kind, func(t *testing.T) {
			t.Log("PROCEDURE ASSERT_PHASE21_SOURCE_GUARD: independently pinned bytes gate all release/slot/trace/native effects")
			reads := 0
			read := func(path string, limit int64) ([]byte, error) {
				reads++
				if limit != 2<<20 || (path != "internal/fixture/a.go" && path != "internal/fixture/b.go") {
					t.Fatal("ASSERT_PHASE21_SOURCE_GUARD unbounded read", path, limit)
				}
				raw := []byte("abc")
				if path == "internal/fixture/b.go" {
					raw = []byte("hello")
				}
				switch kind {
				case "changed-first":
					if path == "internal/fixture/a.go" {
						raw[0] = 'x'
					}
				case "changed-last":
					if path == "internal/fixture/b.go" {
						raw[0] = 'x'
					}
				case "missing":
					return nil, os.ErrNotExist
				case "read-error":
					return raw, io.ErrUnexpectedEOF
				case "wrong-source":
					if path == "internal/fixture/a.go" {
						return []byte("hello"), nil
					}
				case "oversize":
					return make([]byte, limit+1), nil
				}
				return raw, nil
			}
			var release, slot, traceFile, traceStart, native int
			ok := traceCorrectedDuplicateWithSources(traceCorrectedDuplicateFixturePins(), read, func() {
				release++
				slot++
				traceFile++
				traceStart++
				native++
			})
			want := 0
			if kind == "matching" {
				want = 1
			}
			if ok != (want == 1) || release != want || slot != want || traceFile != want || traceStart != want || native != want || reads == 0 || reads > 2 {
				t.Fatalf("ASSERT_PHASE21_SOURCE_GUARD FAIL ok=%v effects=%v reads=%d", ok, []int{release, slot, traceFile, traceStart, native}, reads)
			}
			if (kind == "matching" || kind == "changed-last") && reads != 2 {
				t.Fatal("ASSERT_PHASE21_SOURCE_GUARD FAIL incomplete frame")
			}
			t.Log("ASSERT_PHASE21_SOURCE_GUARD PASS")
		})
	}
}

func TestTraceCorrectedDuplicateSourceGuardFrameBounds(t *testing.T) {
	for _, kind := range []string{"empty", "too-many", "absolute", "traversal", "hidden", "backslash", "bad-hash", "nil-reader", "nil-continuation"} {
		t.Run(kind, func(t *testing.T) {
			want := traceCorrectedDuplicateFixturePins()
			hash := want["internal/fixture/a.go"]
			switch kind {
			case "empty":
				want = nil
			case "too-many":
				for i := 0; i < 17; i++ {
					want[fmt.Sprintf("internal/fixture/%d.go", i)] = hash
				}
			case "absolute":
				want["/internal/fixture/a.go"] = hash
			case "traversal":
				want["internal/../fixture/a.go"] = hash
			case "hidden":
				want["internal/.private/a.go"] = hash
			case "backslash":
				want["internal/fixture\\a.go"] = hash
			case "bad-hash":
				want["internal/fixture/a.go"] = "not-a-digest"
			}
			reads, effects := 0, 0
			read := traceCorrectedDuplicateSourceReader(func(string, int64) ([]byte, error) { reads++; return []byte("abc"), nil })
			next := func() { effects++ }
			if kind == "nil-reader" {
				read = nil
			}
			if kind == "nil-continuation" {
				next = nil
			}
			if traceCorrectedDuplicateWithSources(want, read, next) || reads != 0 || effects != 0 {
				t.Fatal("ASSERT_PHASE21_SOURCE_BOUNDS FAIL", reads, effects)
			}
			t.Log("ASSERT_PHASE21_SOURCE_BOUNDS PASS")
		})
	}
}

func TestTraceCorrectedDuplicateCampaignSourceRefusal(t *testing.T) {
	// No campaign environment or native controller entry: this is the very same
	// frozen-frame continuation boundary used by the opt-in controller.
	for _, kind := range []string{"missing", "read-error", "changed-bytes", "wrong-source"} {
		t.Run(kind, func(t *testing.T) {
			reads := 0
			read := func(path string, limit int64) ([]byte, error) {
				reads++
				if _, ok := traceCorrectedDuplicateSourcePins()[path]; !ok || limit != 2<<20 {
					t.Fatal("unexpected source", path, limit)
				}
				switch kind {
				case "missing":
					return nil, os.ErrNotExist
				case "read-error":
					return []byte("abc"), io.ErrUnexpectedEOF
				case "changed-bytes":
					return []byte("changed campaign source"), nil
				default:
					return []byte("hello"), nil
				}
			}
			var release, slot, traceFile, traceStart, native int
			ok := traceCorrectedDuplicateCampaign(read, func() { release++; slot++; traceFile++; traceStart++; native++ })
			if ok || reads != 1 || release != 0 || slot != 0 || traceFile != 0 || traceStart != 0 || native != 0 {
				t.Fatal("ASSERT_PHASE21_CAMPAIGN_REFUSAL FAIL", ok, reads, release, slot, traceFile, traceStart, native)
			}
			t.Log("ASSERT_PHASE21_CAMPAIGN_REFUSAL PASS zero release/slot/trace/native effects")
		})
	}
}
