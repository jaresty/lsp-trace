package provider

import (
	context "context"
	fmt "fmt"
	censusacquisition "lsp-trace/internal/censusacquisition"
	os "os"
	filepath "path/filepath"
)

// Retained identities are exact canonical paths. For a fresh acquisition also
// reject aliases observed to name one filesystem file (including hard links or
// case aliases on a case-insensitive volume). Do not infer volume semantics from
// GOOS. This observation is not an atomic filesystem snapshot or a custody proof.
// Replay deliberately does not consult the current filesystem.
func rejectSourceAliases(ctx context.Context, workspace string, files []censusacquisition.SourceFile) error {
	type observed struct {
		path string
		info os.FileInfo
	}
	var seen []observed
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := os.Stat(filepath.Join(workspace, filepath.FromSlash(file.Path)))
		if err != nil {
			continue
		} // Supply records unreadable/missing-file outcomes.
		for _, prior := range seen {
			if err := ctx.Err(); err != nil {
				return err
			}
			if os.SameFile(prior.info, info) {
				return fmt.Errorf("selected paths %q and %q name the same filesystem file", prior.path, file.Path)
			}
		}
		seen = append(seen, observed{file.Path, info})
	}
	return ctx.Err()
}
