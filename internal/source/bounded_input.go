package source

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"
)

// ReadRegularInputBounded returns only a complete, bounded regular-file read.
// It uses shared os.Root access for trusted local workspaces: symlink escape
// and observed nonregular files fail closed; contained symlinks are permitted.
// It does not freeze the source tree or protect against hostile replacement,
// including a FIFO replacement that blocks open.
// The caller owns the bytes; no recorder or content cache retains them.
func ReadRegularInputBounded(root *os.Root, name string, maxBytes int64) ([]byte, error) {
	if root == nil || maxBytes < 1 || maxBytes > 1<<30 {
		return nil, errors.New("invalid bounded input root or byte limit")
	}
	file, err := openRegularInput(root, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > maxBytes {
		return nil, errors.New("input exceeds byte limit")
	}
	return content, nil
}

// ReadRegularInputContext reads a complete regular file from a trusted local
// workspace through os.Root, without a byte quota. Contained symlinks are allowed.
// Cancellation is checked before open, between reads and after reading; it cannot
// interrupt a blocked open or filesystem syscall. This is not atomic no-follow,
// adversarial replacement/FIFO protection, or a stable filesystem snapshot.
func ReadRegularInputContext(ctx context.Context, root *os.Root, name string) ([]byte, error) {
	if ctx == nil {
		return nil, errors.New("input context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	file, err := openRegularInput(root, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(regularInputReader{ctx, file})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return content, nil
}

type regularInputReader struct {
	ctx  context.Context
	file io.Reader
}

func (r regularInputReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}

func openRegularInput(root *os.Root, name string) (*os.File, error) {
	if root == nil {
		return nil, errors.New("input root required")
	}
	if name == "" || name == "." || name == ".." || path.IsAbs(name) || path.Clean(name) != name || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\\x00:") {
		return nil, errors.New("input path must be a canonical root-relative path")
	}
	// Follow contained symlinks using os.Root's containment rules. These checks
	// catch observed nonregular inputs and ordinary identity changes; they do
	// not make the check/open sequence atomic against hostile replacement.
	before, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("input must be a regular file")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		file.Close()
		return nil, errors.New("input must be a regular file")
	}
	if !os.SameFile(before, info) {
		file.Close()
		return nil, errors.New("input identity changed during open")
	}
	return file, nil
}
