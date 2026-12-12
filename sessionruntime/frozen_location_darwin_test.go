package sessionruntime_test

import (
	"lsp-trace/internal/acquisition/sessionclient"
	"lsp-trace/sessionruntime"
	"testing"
)

func TestFrozenLocationStoredReference(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		sessionruntime.ExerciseFrozenLocation(t, false, sessionclient.FolderLocationProbePrivate)
	})
	t.Run("bad-reference", func(t *testing.T) {
		sessionruntime.ExerciseFrozenLocation(t, true, sessionclient.FolderLocationProbePrivate)
	})
}
