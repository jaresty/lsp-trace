package groupingv5

import (
	gp "lsp-trace/internal/graphprovenance"
	sg "lsp-trace/internal/structuralgrouping"
)

// Test-only observation of the same fresh-open facts used by native projection.
func NativeFactsForTest(opened gp.NativeOpened) (sg.GroupingFacts, error) { return nativeFacts(opened) }
