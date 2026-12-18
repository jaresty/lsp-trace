package main

import (
	"fmt"
	"io"
	"lsp-trace/internal/inventoryview"
)

// This dispatch is platform-independent and deliberately has no owner dependencies.
func runCensusInventoryRead(args []string, stdout, stderr io.Writer) int {
	if err := inventoryview.Run(args, stdout); err != nil {
		fmt.Fprintln(stderr, "inventory:", err)
		return 1
	}
	return 0
}
