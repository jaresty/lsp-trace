package main

import "strings"

// Recognize only the removed ordinary-owner operation slot, not operand values.
// This platform-independent check precedes durable dispatch and all store IO.
func retiredCensusOwnerOperation(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--machine":
			continue
		case arg == "--store" || arg == "--publication-root":
			i++
			continue
		case strings.HasPrefix(arg, "--publication-root="):
			continue
		case strings.HasPrefix(arg, "-"):
			return false // malformed syntax remains the durable parser's responsibility
		}
		switch arg {
		case "status", "acquire", "seal", "inspect-retained", "next-range", "prepared-range", "verify-prepared", "terminal-prepared", "prepare-describe", "prepare-source-page", "verify-ranges":
			return true
		}
		return false // task/read/submit/start-retained and their operands are not owner operations
	}
	return false
}
