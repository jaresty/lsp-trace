package main

import (
	_ "embed"
	"fmt"
	"io"
)

const retainedWorkSkillName = "lsp-trace-retained-work"
const removedInventorySkillName = "lsp-trace-feature-inventory"
const skillsUsage = "usage: lsp-trace skills show " + retainedWorkSkillName
const skillsRoles = "Optional parent guidance: lsp-trace skills show " + retainedWorkSkillName + "; workers use native help/handoffs: inventory --help or refactor work --help."

// The parent product asset is compiled into the executable. Never read a
// workspace, configuration, artifact store or mutable skill file at runtime.
//
//go:embed embedded-skills/lsp-trace-retained-work/SKILL.md
var retainedWorkSkill string

func runSkills(args []string, out, stderr io.Writer) int {
	write := func(text string) int {
		n, err := io.WriteString(out, text)
		if err == nil && n != len(text) {
			err = io.ErrShortWrite
		}
		if err != nil {
			fmt.Fprintln(stderr, "skills: output failed:", err)
			return 1
		}
		return 0
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		return write(skillsUsage + "\n" + skillsRoles + "\nRead-only embedded skill; no config, provider, store or installation.\n")
	}
	if len(args) != 2 || args[0] != "show" {
		fmt.Fprintln(stderr, skillsUsage)
		return 2
	}
	switch args[1] {
	case retainedWorkSkillName:
		return write(retainedWorkSkill)
	case removedInventorySkillName:
		fmt.Fprintf(stderr, "skills: %s removed; %s is parent guidance, not a worker-skill alias; workers use native help/handoffs: inventory --help or refactor work --help.\n", removedInventorySkillName, retainedWorkSkillName)
		return 2
	default:
		fmt.Fprintf(stderr, "skills: unknown skill %q; available: %s (parent guidance); workers use native help/handoffs\n", args[1], retainedWorkSkillName)
		return 2
	}
}
