package main

import (
	_ "embed"
	"fmt"
	"io"
)

const inventorySkillName = "lsp-trace-feature-inventory"
const skillsUsage = "usage: lsp-trace skills show " + inventorySkillName

// One canonical product asset, compiled into the executable. Never read a
// workspace, configuration, artifact store or mutable skill file at runtime.
//
//go:embed embedded-skills/lsp-trace-feature-inventory/SKILL.md
var inventorySkill string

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
		return write(skillsUsage + "\nRead-only embedded skill; no config, provider, store or installation.\n")
	}
	if len(args) != 2 || args[0] != "show" {
		fmt.Fprintln(stderr, skillsUsage)
		return 2
	}
	if args[1] != inventorySkillName {
		fmt.Fprintf(stderr, "skills: unknown skill %q; available: %s\n", args[1], inventorySkillName)
		return 2
	}
	return write(inventorySkill)
}
