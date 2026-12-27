package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	inv "lsp-trace/inventory"
)

// Keep the original slice's typed convenience entry while sharing the one
// checked offline owner lifetime with all continuation commands.
func runInventoryRead(ctx context.Context, directory string, selection inv.Selection, out, stderr io.Writer) int {
	raw, err := json.Marshal(selection)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return runInventoryWithQuestion(ctx, []string{"read", directory, string(raw)}, nil, out, stderr, nil)
}
