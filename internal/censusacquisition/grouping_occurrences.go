package censusacquisition

import (
	"context"
	sg "lsp-trace/internal/structuralgrouping"
)

func groupingOccurrences(ctx context.Context, e []GroupingExecution) (MixedOccurrenceInput, error) {
	return sg.Occurrences(ctx, sharedFacts(GroupingFacts{Executions: e}).Executions)
}
