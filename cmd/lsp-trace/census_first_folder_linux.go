package main

import (
	"context"
	"io"
	ai "lsp-trace/internal/applicationinventory"
)

func firstFolderStart(context.Context, censusCLIOptions, ai.DurableStore, ai.InventoryJobStatus, censusInventoryConstruction, io.Writer, io.Writer) (bool, int) {
	return false, 0
}

func sealCandidateRange(context.Context, ai.DurableStore, string, string, io.Writer, func(error) int) (bool, int) {
	return false, 0
}
func consumeAdvertisedRange(_ context.Context, _ ai.DurableStore, _, _ string, _ censusInventoryConstruction, _, _ io.Writer, fail func(error) int) int {
	return fail(ai.ErrDurableInventory)
}

func prepareAdvertisedPage(_ context.Context, _ ai.DurableStore, _, _ string, _ io.Writer, fail func(error) int) int {
	return fail(ai.ErrDurableInventory)
}
func verifyAdvertisedRanges(_ context.Context, _ ai.DurableStore, _, _ string, _ io.Writer, fail func(error) int) int {
	return fail(ai.ErrDurableInventory)
}

func preparedTerminalAction(context.Context, ai.DurableStore, string, string) string { return "" }
func consumePreparedTerminal(_ context.Context, _ ai.DurableStore, _, _, _ string, _ censusInventoryConstruction, _ io.Writer, fail func(error) int) int {
	return fail(ai.ErrDurableInventory)
}
func consumePreparedOrdinal(_ context.Context, _ ai.DurableStore, _, _ string, _ censusInventoryConstruction, _ io.Writer, fail func(error) int) int {
	return fail(ai.ErrDurableInventory)
}
