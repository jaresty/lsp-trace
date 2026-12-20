package inventorysuccessor

import (
	"context"
	"errors"
	"fmt"

	"lsp-trace/internal/publication"
)

// Retained binding policy is shared. Replaying common evidence still requires
// the Darwin-only FolderPartitionsV2/projectController implementation. Until
// that mechanism is portable, do not substitute metadata for verified evidence.
func verifyDescribeHandoffEvidence(context.Context, *publication.Root, preparedDescribeHandoff, string) error {
	return fmt.Errorf("Describe handoff partition evidence replay on linux: %w", errors.ErrUnsupported)
}
