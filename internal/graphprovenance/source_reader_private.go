package graphprovenance

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"lsp-trace/internal/fileuri"
)

// Source reads assume a trusted local workspace of ordinary files. os.Root owns
// containment, including contained symlinks; this is not a hostile-filesystem,
// atomic no-follow, nonblocking special-file, or ancestor-revalidation boundary.
// Hooks are per-instance private fault instrumentation, never public authority.
// The owner serializes reads, hook changes, and Close.
type sourceReadOpsPrivateV1 struct {
	hook      func(stage, name string, info os.FileInfo) error
	read      func(*os.File, []byte) (int, error)
	close     func(*os.File) error
	closeRoot func(*os.Root) error
}

type sourceRootPrivateV1 struct {
	root   *os.Root
	ops    sourceReadOpsPrivateV1
	closed bool
}

// sourceWorkspacePathPrivateV1 converts an admitted URI for an actual local open.
// Lexical URI validation alone is neither native-path admission nor authority.
func sourceWorkspacePathPrivateV1(uri string) (string, error) {
	p, err := fileuri.RetainedURIPath(uri)
	if err != nil {
		return "", err
	}
	native := filepath.FromSlash(p)
	// A retained local-drive URI has an extra leading slash. Remove it only for
	// a native volume; otherwise a POSIX host could open a foreign /C:/ tree.
	if len(p) >= 4 && p[2] == ':' && p[3] == '/' {
		native = filepath.FromSlash(p[1:])
		if filepath.VolumeName(native) == "" {
			return "", errors.New("private source workspace is not native")
		}
	}
	if !filepath.IsAbs(native) || filepath.Clean(native) != native || fileuri.FromPath(native) != uri {
		return "", errors.New("private source workspace native roundtrip")
	}
	return native, nil
}

func openSourceRootPrivateV1(ctx context.Context, workspace string) (*sourceRootPrivateV1, error) {
	return openSourceRootWithOpsPrivateV1(ctx, workspace, sourceReadOpsPrivateV1{})
}

func openSourceRootWithOpsPrivateV1(ctx context.Context, workspace string, ops sourceReadOpsPrivateV1) (root *sourceRootPrivateV1, err error) {
	if ctx == nil || !filepath.IsAbs(workspace) || filepath.Clean(workspace) != workspace || len(workspace) > 8192 || strings.ContainsRune(workspace, '\x00') {
		return nil, errors.New("private source root path")
	}
	// Count native components, excluding the volume and root separator. Unlike
	// member names, a native absolute workspace may contain a drive separator.
	rel := strings.TrimPrefix(workspace, filepath.VolumeName(workspace))
	rel = strings.TrimPrefix(filepath.ToSlash(rel), "/")
	if rel != "" && len(strings.Split(rel, "/")) > MaxDepthV2 {
		return nil, errors.New("private source root depth")
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	r := &sourceRootPrivateV1{ops: ops}
	defer func() {
		err = errors.Join(err, ctx.Err())
		if err != nil {
			err = errors.Join(err, r.Close())
			root = nil
		}
	}()
	r.root, err = os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	if err = r.event(ctx, "root-opened", workspace, nil); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *sourceRootPrivateV1) closeFile(f *os.File) error {
	if r.ops.close != nil {
		return r.ops.close(f)
	}
	return f.Close()
}

func (r *sourceRootPrivateV1) Close() error {
	if r == nil || r.closed {
		return nil
	}
	r.closed = true
	if r.root == nil {
		return nil
	}
	if r.ops.closeRoot != nil {
		return r.ops.closeRoot(r.root)
	}
	return r.root.Close()
}

func (r *sourceRootPrivateV1) event(ctx context.Context, stage, name string, info os.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var err error
	if r.ops.hook != nil {
		err = r.ops.hook(stage, name, info)
	}
	return errors.Join(err, ctx.Err())
}

func readSourcePrivateV1(ctx context.Context, root *sourceRootPrivateV1, name string, limit int64) ([]byte, error) {
	return root.read(ctx, name, limit)
}

func (r *sourceRootPrivateV1) read(ctx context.Context, name string, limit int64) (raw []byte, err error) {
	if ctx == nil || limit < 1 || limit > MaxFileBytes || name == "" || name == "." || path.IsAbs(name) || path.Clean(name) != name || strings.HasPrefix(name, "../") || name == ".." || strings.ContainsAny(name, "\\\x00:") || len(name) > 8192 {
		return nil, errors.New("private source input bounds/path")
	}
	if r == nil || r.closed || r.root == nil {
		return nil, errors.New("private source root retired")
	}
	if len(strings.Split(name, "/")) > MaxDepthV2 {
		return nil, errors.New("private source path depth")
	}
	var f *os.File
	defer func() {
		if f != nil {
			err = errors.Join(err, r.closeFile(f))
		}
		err = errors.Join(err, ctx.Err())
		if err != nil {
			raw = nil
		}
	}()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	native := filepath.FromSlash(name)
	before, err := r.root.Stat(native)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("input must be a regular file")
	}
	if before.Size() < 0 || before.Size() > limit {
		return nil, errors.New("input exceeds byte limit")
	}
	if err = r.event(ctx, "before-file-open", name, before); err != nil {
		return nil, err
	}
	f, err = r.root.Open(native)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if err = r.event(ctx, "file-opened", name, info); err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return nil, errors.New("private source file changed at open")
	}
	if info.Size() < 0 || info.Size() > limit {
		return nil, errors.New("input exceeds byte limit")
	}
	if err = r.event(ctx, "before-read", name, info); err != nil {
		return nil, err
	}
	// Read at most limit+1 bytes, not a size-based snapshot. Exact observed bytes
	// go to the existing expected-byte/hash binding; metadata is not a snapshot.
	reader := sourceContextReaderPrivateV1{ctx: ctx, file: f, read: r.ops.read}
	raw, err = io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("input exceeds byte limit")
	}
	if err = r.event(ctx, "file-read", name, info); err != nil {
		return nil, err
	}
	return raw, nil
}

type sourceContextReaderPrivateV1 struct {
	ctx  context.Context
	file *os.File
	read func(*os.File, []byte) (int, error)
}

func (r sourceContextReaderPrivateV1) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	var n int
	var err error
	if r.read == nil {
		n, err = r.file.Read(p)
	} else {
		n, err = r.read(r.file, p)
	}
	if canceled := r.ctx.Err(); canceled != nil {
		return n, errors.Join(err, canceled)
	}
	return n, err
}
