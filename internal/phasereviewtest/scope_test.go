package phasereviewtest

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestHistoricalPhaseReviewExplicitBaselineAndChanges(t *testing.T) {
	baseline := strings.Repeat("a", 40)
	commands := [][]string{{"rev-parse", "--verify", baseline + "^{commit}"}, {"diff", "--name-only", "--no-renames", "-z", baseline, "--"}, {"ls-files", "--others", "--exclude-standard", "-z"}}
	for _, scenario := range []string{"allowed", "tracked-forbidden", "untracked-forbidden", "rename-old-forbidden", "wrong-baseline", "command-error", "malformed"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			run := func(args ...string) ([]byte, error) {
				if calls >= len(commands) || !reflect.DeepEqual(args, commands[calls]) {
					t.Fatalf("ASSERT_EXACT_BASELINE_COMMAND: %v", args)
				}
				calls++
				if scenario == "command-error" {
					return nil, fmt.Errorf("controlled failure")
				}
				if calls == 1 {
					if scenario == "wrong-baseline" {
						return []byte(strings.Repeat("b", 40)), nil
					}
					return []byte(baseline + "\n"), nil
				}
				if calls == 2 {
					switch scenario {
					case "tracked-forbidden":
						return []byte("outside.go\x00"), nil
					case "rename-old-forbidden":
						return []byte("outside.go\x00internal/owner.go\x00"), nil
					case "malformed":
						return []byte("unterminated"), nil
					}
					return []byte("internal/owner.go\x00"), nil
				}
				if scenario == "untracked-forbidden" {
					return []byte("outside.go\x00"), nil
				}
				return nil, nil
			}
			err := reviewWithRunner(baseline, map[string]bool{"internal/owner.go": true}, run)
			if (err == nil) != (scenario == "allowed") {
				t.Fatalf("ASSERT_BASELINE_BOUND_SCOPE: %s %v", scenario, err)
			}
			if scenario == "allowed" && calls != 3 {
				t.Fatal("ASSERT_TRACKED_AND_UNTRACKED_CHECKED")
			}
		})
	}
}

func TestHistoricalPhaseScopeControlled(t *testing.T) {
	allowed := map[string]bool{"internal/owner.go": true, "internal/space name.go": true}
	for _, paths := range [][]string{nil, {"internal/owner.go"}, {"internal/space name.go"}} {
		if err := CheckPaths(allowed, paths); err != nil {
			t.Fatal(err)
		}
	}
	for _, paths := range [][]string{{"go.mod"}, {"internal/owner.go", "other.go"}, {""}, {"../internal/owner.go"}, {"internal/../internal/owner.go"}, {"/internal/owner.go"}} {
		if err := CheckPaths(allowed, paths); err == nil {
			t.Fatalf("ASSERT_PHASE_FORBIDDEN_OR_MALFORMED: %q", paths)
		}
	}
	for _, raw := range []string{"missing terminator", "\x00", "internal/owner.go\x00\x00"} {
		if _, err := ParsePaths([]byte(raw)); err == nil {
			t.Fatalf("ASSERT_PHASE_MALFORMED_LIST: %q", raw)
		}
	}
	parsed, err := ParsePaths([]byte("internal/owner.go\x00internal/space name.go\x00"))
	if err != nil || len(parsed) != 2 || CheckPaths(allowed, parsed) != nil {
		t.Fatal("ASSERT_PHASE_NUL_PATH_PRESERVATION", err)
	}
	// No git invocation or dependence on current dirty status is needed for these.
	for _, baseline := range []string{"", "HEAD", "short", "--option"} {
		if err := ReviewWorktree(t.TempDir(), baseline, allowed); err == nil {
			t.Fatal("ASSERT_PHASE_EXPLICIT_BASELINE_REQUIRED")
		}
	}
}
