package publication

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ReadVerifiedBoundFileChecked has the custody checks of ReadVerifiedBoundFile,
// but a successful return also requires successful release of every descriptor
// opened by this read. It borrows root, never reopens its pathname, and does not
// close root's file or directory handle. Digest/expected-byte checks remain the
// caller's responsibility: selector bytes alone are not trusted hash authority.
func ReadVerifiedBoundFileChecked(root *Root, selector string, limit int64) ([]byte, error) {
	return ReadVerifiedBoundFileCheckedContext(context.Background(), root, selector, limit)
}

// ReadVerifiedBoundFileCheckedContext additionally checks cancellation before
// acquisition, between stream reads, and after owned cleanup. It cannot preempt
// a blocked OS syscall.
// All owned handles are still released, including after cancellation.
func ReadVerifiedBoundFileCheckedContext(ctx context.Context, root *Root, selector string, limit int64) ([]byte, error) {
	return readVerifiedBoundFileMode(ctx, root, selector, limit, false)
}

// ReadVerifiedBoundFileExactContext has no application byte quota. expected is
// an integrity requirement, not a quota: mismatching file length is refused.
// It retains the same custody, cancellation and checked-close responsibilities.
func ReadVerifiedBoundFileExactContext(ctx context.Context, root *Root, selector string, expected int64) ([]byte, error) {
	return readVerifiedBoundFileMode(ctx, root, selector, expected, true)
}

var ErrBoundFileLength = errors.New("bound file exact length mismatch")

func validBoundReadSize(size int64, exact bool) bool {
	if exact {
		return size >= 0 && uint64(size) <= uint64(^uint(0)>>1)
	}
	return size > 0 && size != 1<<63-1
}
func readVerifiedBoundFileMode(ctx context.Context, root *Root, selector string, limit int64, exact bool) (raw []byte, err error) {
	if ctx == nil {
		return nil, ErrBoundFilePolicy
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if root == nil || root.handle == nil || !validBoundReadSize(limit, exact) {
		return nil, errors.Join(ErrBoundFilePolicy, errors.New("private root and finite positive bound required"))
	}
	if err = root.ValidatePrivate(); err != nil {
		return nil, errors.Join(ErrBoundFilePolicy, err)
	}
	if selector == "" || strings.IndexByte(selector, 0) >= 0 || filepath.IsAbs(selector) || !filepath.IsLocal(selector) {
		return nil, ErrBoundFilePolicy
	}
	parts, err := selectorPathParts(runtime.GOOS, selector)
	if err != nil {
		return nil, errors.Join(ErrBoundFilePolicy, err)
	}
	pinned, err := root.handle.Stat(".")
	if err != nil || !os.SameFile(root.info, pinned) {
		return nil, errors.Join(ErrBoundFilePolicy, err)
	}

	// Unlike existingTarget, this walk retains every opened parent until checked
	// release. Each child enters ownership immediately, including on failed Stat.
	// The borrowed canonical root is deliberately absent from parents.
	handles := &boundFileReadHandles{}
	defer func() {
		if handles != nil {
			handles.finishContext(ctx, &raw, &err)
		}
	}()
	current := root.file
	for _, part := range parts[:len(parts)-1] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// This existing primitive is O_DIRECTORY|O_NOFOLLOW on supported
		// systems. It does not acquire or reopen the borrowed root pathname.
		child, e := openObservedDirectory(current, part)
		if e != nil {
			return nil, errors.Join(ErrBoundFilePolicy, e)
		}
		handles.parents = append(handles.parents, child)
		info, e := child.Stat()
		if e != nil || !info.IsDir() {
			return nil, errors.Join(ErrBoundFilePolicy, e)
		}
		current = child
	}
	// A descriptor-only private view supplies the existing no-follow/nonblocking
	// data opener. It is not an OpenRoot result and is never closed as a Root.
	file, err := openObservedContent(&Root{file: current}, parts[len(parts)-1])
	if err != nil {
		return nil, err
	}
	handles.data = file
	before, err := file.Stat()
	if err != nil {
		return nil, errors.Join(ErrBoundFilePolicy, err)
	}
	owned := handles
	handles = nil // transfer all newly owned handles, not the borrowed root
	return owned.readModeContext(ctx, root.info, before, limit, exact)
}

// Only this private IO boundary is substitutable by in-package fault tests.
// Production supplies only the actual descriptor values opened above;
// there is no global hook, exported cleanup assertion, or caller callback.
type contextBoundReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextBoundReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p)
	if e := r.ctx.Err(); e != nil {
		return n, e
	}
	return n, err
}

type boundFileReadData interface {
	io.ReadCloser
	Stat() (os.FileInfo, error)
}
type boundFileReadHandles struct {
	data    boundFileReadData
	parents []io.Closer // acquisition order; root itself is never owned here
}

func checkedBoundFileMetadata(rootInfo, fileInfo os.FileInfo) bool {
	return fileInfo != nil && fileInfo.Mode().IsRegular() && fileInfo.Mode().Perm() == 0o600 && validPublishedMetadata(rootInfo, fileInfo)
}

func (h *boundFileReadHandles) finish(raw *[]byte, err *error) {
	if h.data != nil {
		*err = errors.Join(*err, h.data.Close())
		h.data = nil
	}
	for i := len(h.parents) - 1; i >= 0; i-- {
		*err = errors.Join(*err, h.parents[i].Close())
	}
	h.parents = nil
	if *err != nil {
		*raw = nil
	}
}

// Cleanup belongs to the operation: a Close may itself observe cancellation.
// Join only after every owned handle is released, retaining earlier causes.
func (h *boundFileReadHandles) finishContext(ctx context.Context, raw *[]byte, err *error) {
	h.finish(raw, err)
	if e := ctx.Err(); e != nil {
		*raw = nil
		*err = errors.Join(*err, e)
	}
}

func (h *boundFileReadHandles) read(rootInfo, before os.FileInfo, limit int64) ([]byte, error) {
	return h.readContext(context.Background(), rootInfo, before, limit)
}

func (h *boundFileReadHandles) readContext(ctx context.Context, rootInfo, before os.FileInfo, limit int64) ([]byte, error) {
	return h.readModeContext(ctx, rootInfo, before, limit, false)
}
func (h *boundFileReadHandles) readModeContext(ctx context.Context, rootInfo, before os.FileInfo, limit int64, exact bool) (raw []byte, err error) {
	defer h.finishContext(ctx, &raw, &err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h.data == nil || !validBoundReadSize(limit, exact) || !checkedBoundFileMetadata(rootInfo, before) {
		return nil, ErrBoundFilePolicy
	}
	if exact && before.Size() != limit {
		return nil, ErrBoundFileLength
	}
	if before.Size() > limit {
		return nil, ErrBoundFileLimit
	}
	opened, err := h.data.Stat()
	if err != nil || !os.SameFile(before, opened) {
		return nil, errors.Join(ErrBoundFilePolicy, err)
	}
	readSize := limit
	if !exact {
		readSize++
	} // legacy bounded mode reserves its lookahead above
	raw, err = io.ReadAll(io.LimitReader(contextBoundReader{ctx, h.data}, readSize))
	if err != nil {
		return nil, err
	}
	if exact {
		if int64(len(raw)) != limit {
			return nil, ErrBoundFileLength
		}
		var extra [1]byte
		n, e := contextBoundReader{ctx, h.data}.Read(extra[:])
		if e != nil && e != io.EOF {
			return nil, e
		}
		if n != 0 {
			return nil, ErrBoundFileLength
		}
	}
	if int64(len(raw)) > limit {
		return nil, ErrBoundFileLimit
	}
	after, err := h.data.Stat()
	if err != nil || !os.SameFile(opened, after) || after.Size() != int64(len(raw)) || !checkedBoundFileMetadata(rootInfo, after) {
		return nil, errors.Join(ErrBoundFilePolicy, err)
	}
	return raw, nil
}
