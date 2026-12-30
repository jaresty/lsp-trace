package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"lsp-trace/refactoring"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const refactoringWorkUsage = "refactor work start REPORT_JSON DIRECTORY --pair N [--pair N ...] | claim DIRECTORY --worker ID --request ID [--size N] | read DIRECTORY --task ID [--after TOKEN] [--size N] | submit DIRECTORY ANSWER_JSON | release DIRECTORY --assignment ID --worker ID"

const triageWorkGuidance = "Read enough selected pair and endpoint evidence in Reading.Parts[].Text (or Parts[].Text for read) before choosing a supported disposition. Unread pages are not missing or insufficient evidence in the full report. Continue with ReadNext; if you cannot finish, release the active assignment. Pair and endpoints precede Header, but large records may span pages; retain qualifications and consult later Header/provenance as needed. Only investigate-further or insufficient-evidence are allowed; neither approves refactoring. Replace both Example.Disposition and Example.Rationale using evidence, preserving all binding fields. Save the exact answer to your own file before Submit; replace <ANSWER_JSON_PATH>. On lost acknowledgement retry the identical answer, not an edited answer. ReplayClaim uses the original worker/request to recover its disposition, not allocate more work. After completion or release, use a NEW request for more work; replace <NEW_REQUEST_ID> with a new identifier. Release is explicit, not repeatable; recover its outcome with ReplayClaim. Actions are argv arrays, not shell strings; do not execute placeholders literally. Reading grants no completion credit."

// These envelopes add CLI guidance only; they are never persisted in the job.
type triageWorkPresentation struct {
	Guidance string
	Actions  map[string][]string
	refactoring.TriageWork
}

type triageReadPresentation struct {
	Guidance string
	Actions  map[string][]string
	refactoring.TriagePage
}

func triageReadActions(binary, dir string, page refactoring.TriagePage, size int) map[string][]string {
	args := func(token string) []string {
		return []string{binary, "refactor", "work", "read", dir, "--task", page.Task.ID, "--after", token, "--size", strconv.Itoa(size)}
	}
	actions := map[string][]string{"ReplayRead": args(page.Replay)}
	if page.Next != "" {
		actions["ReadNext"] = args(page.Next)
	}
	return actions
}

func presentTriageWork(binary, dir string, work refactoring.TriageWork, size int) triageWorkPresentation {
	a := work.Assignment
	actions := map[string][]string{
		"ReplayClaim": {binary, "refactor", "work", "claim", dir, "--worker", a.Worker, "--request", a.Request},
	}
	if work.Disposition == "active" {
		actions["Release"] = []string{binary, "refactor", "work", "release", dir, "--assignment", a.ID, "--worker", a.Worker}
		if work.Reading == nil || work.PostAssignmentError != "" {
			actions["ReadStart"] = []string{binary, "refactor", "work", "read", dir, "--task", a.Task.ID, "--size", strconv.Itoa(size)}
		} else {
			for key, argv := range triageReadActions(binary, dir, *work.Reading, size) {
				actions[key] = argv
			}
			actions["Submit"] = []string{binary, "refactor", "work", "submit", dir, "<ANSWER_JSON_PATH>"}
		}
	} else {
		actions["MoreWork"] = []string{binary, "refactor", "work", "claim", dir, "--worker", a.Worker, "--request", "<NEW_REQUEST_ID>"}
	}
	return triageWorkPresentation{triageWorkGuidance, actions, work}
}

func runRefactorWork(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	fail := func(e error) int { fmt.Fprintln(stderr, e); return 1 }
	usage := func() int { fmt.Fprintln(stderr, "usage: lsp-trace "+refactoringWorkUsage); return 2 }
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(out, refactoringWorkUsage)
		fmt.Fprintln(out, triageWorkGuidance)
		fmt.Fprintln(out, refactoring.TriageCeiling)
		return 0
	}
	if ctx == nil {
		return fail(refactoring.ErrTriage)
	}
	if len(args) < 2 {
		return usage()
	}
	action, dir := args[0], args[1]
	positional := 2
	if action == "start" || action == "submit" {
		positional = 3
	}
	if len(args) < positional {
		return usage()
	}
	for _, a := range args[1:positional] {
		if !inventoryArgument(a) || strings.HasPrefix(a, "--") {
			return usage()
		}
	}
	flags := map[string]string{}
	var pairs []int
	allowed := map[string]bool{}
	switch action {
	case "start":
		allowed["--pair"] = true
		dir = args[2]
	case "claim":
		allowed["--worker"] = true
		allowed["--request"] = true
		allowed["--size"] = true
	case "read":
		allowed["--task"] = true
		allowed["--after"] = true
		allowed["--size"] = true
	case "release":
		allowed["--assignment"] = true
		allowed["--worker"] = true
	case "submit":
	default:
		return usage()
	}
	if (len(args)-positional)%2 != 0 {
		return usage()
	}
	for i := positional; i < len(args); i += 2 {
		key, value := args[i], args[i+1]
		if !allowed[key] || !inventoryArgument(value) || strings.HasPrefix(value, "--") || flags[key] != "" && key != "--pair" {
			return usage()
		}
		flags[key] = value
		if key == "--pair" {
			n, e := strconv.Atoi(value)
			if e != nil || n < 0 || strconv.Itoa(n) != value {
				return usage()
			}
			pairs = append(pairs, n)
		}
	}
	size := 1
	if value := flags["--size"]; value != "" {
		n, e := strconv.Atoi(value)
		if e != nil || n < 1 || strconv.Itoa(n) != value {
			return usage()
		}
		size = n
	}
	if action == "start" && len(pairs) == 0 || action == "claim" && (flags["--worker"] == "" || flags["--request"] == "") || action == "read" && flags["--task"] == "" || action == "release" && (flags["--assignment"] == "" || flags["--worker"] == "") {
		return usage()
	}
	encode := func(value any) int {
		if e := json.NewEncoder(out).Encode(value); e != nil {
			return fail(e)
		}
		if e := ctx.Err(); e != nil {
			return fail(e)
		}
		return 0
	}
	if action == "start" {
		_, e := refactoring.StartTriage(ctx, args[1], dir, pairs)
		if e != nil {
			return fail(e)
		}
		return encode(struct{ Version, Qualification, Directory string }{refactoring.TriageVersion, refactoring.TriageCeiling, dir})
	}
	// Resolve the action executable before admission or assignment/release mutation.
	// Never advertise a guessed PATH-dependent command after committing work.
	var binary string
	if action == "claim" || action == "read" || action == "release" {
		var e error
		binary, e = os.Executable()
		if e != nil {
			return fail(fmt.Errorf("pair triage: resolve executable: %w", e))
		}
		if !filepath.IsAbs(binary) {
			return fail(errors.New("pair triage: executable path is not absolute"))
		}
	}
	presentationDir := dir
	if action != "read" {
		path, release, e := inventoryAdmit(filepath.Join(dir, "triage.json"))
		if e != nil {
			return fail(e)
		}
		defer func() {
			if e := release(); e != nil {
				fmt.Fprintln(stderr, e)
				code = 1
			}
		}()
		dir = filepath.Dir(path)
	}
	job, e := refactoring.OpenTriage(dir)
	if e != nil {
		return fail(e)
	}
	switch action {
	case "claim":
		work, e := job.Claim(ctx, flags["--worker"], flags["--request"])
		if e != nil {
			return fail(e)
		}
		if work.Disposition == "active" {
			page, e := job.Read(ctx, work.Assignment.Task.ID, "", size)
			if e != nil {
				work.PostAssignmentError = e.Error()
			} else {
				work.Reading = &page
			}
		}
		code = encode(presentTriageWork(binary, presentationDir, work, size))
		if work.PostAssignmentError != "" {
			fmt.Fprintln(stderr, "pair triage: assignment committed; presentation failed:", work.PostAssignmentError)
			return 1
		}
		return code
	case "read":
		page, e := job.Read(ctx, flags["--task"], flags["--after"], size)
		if e != nil {
			return fail(e)
		}
		return encode(triageReadPresentation{triageWorkGuidance, triageReadActions(binary, dir, page, size), page})
	case "release":
		work, e := job.Release(ctx, flags["--assignment"], flags["--worker"])
		if e != nil {
			return fail(e)
		}
		return encode(presentTriageWork(binary, presentationDir, work, size))
	case "submit":
		raw, e := os.ReadFile(args[2])
		if e != nil {
			return fail(e)
		}
		answer, e := refactoring.DecodeTriageAnswer(raw)
		if e != nil {
			return fail(e)
		}
		receipt, e := job.Submit(ctx, answer)
		if e != nil {
			return fail(e)
		}
		if code := encode(receipt); code != 0 {
			fmt.Fprintln(stderr, "pair triage: response committed; retry the identical answer")
			return code
		}
		return 0
	}
	return fail(errors.New("unreachable triage operation"))
}
