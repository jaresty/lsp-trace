package scopejob

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lsp-trace/internal/publication"
)

func TestScopeJobPublicationMetadataAndUnknownNames(t *testing.T) {
	for _, extra := range []string{"", ".unknown", "unknown.json"} {
		t.Run("entry-"+extra, func(t *testing.T) {
			_, root, path := fixture(t)
			if _, err := publication.PublishBoundFile(root, "packet-head.json", []byte("head"), func([]byte) error { return nil }); err != nil {
				t.Fatal(err)
			}
			if extra != "" {
				if err := os.WriteFile(filepath.Join(path, extra), []byte("ordinary application entry"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			limit := uint64(1)
			if extra != "" {
				limit = 4
			} // Reject unknown names, not merely overflow.
			err := inspectOwnedNames(context.Background(), root, "v2-fixture", limit, 0, 0, false)
			if extra == "" {
				if err != nil {
					t.Fatal("valid metadata hid full application coverage", err)
				}
			} else if !errors.Is(err, ErrIntegrity) {
				t.Fatal("unknown entry accepted", err)
			}
		})
	}
}
