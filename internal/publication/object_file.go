package publication

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ValidateDirectory checks the opened capability, not directory privacy.
// It does not change permissions or claim exclusive access to user files.
func (r *Root) ValidateDirectory() error {
	if r == nil || r.file == nil || r.handle == nil || r.info == nil {
		return ErrBoundFilePolicy
	}
	info, err := r.file.Stat()
	if err != nil {
		return err
	}
	held, err := r.handle.Stat(".")
	if err != nil {
		return err
	}
	if !info.IsDir() || !held.IsDir() || !os.SameFile(r.info, info) || !os.SameFile(info, held) {
		return ErrBoundFilePolicy
	}
	return nil
}

// ConfiguredObjectStore keeps configured namespaces on their legacy accounting
// route, including an expectation retained before a marker disappears. This
// conservative discovery is not a quota reservation or a portability claim.
func (r *Root) ConfiguredObjectStore() (bool, error) {
	if err := r.ValidateDirectory(); err != nil {
		return false, err
	}
	if r.storageExpected || storageNamespaceExpected(r.path) {
		return true, nil
	}
	canonical, err := filepath.EvalSymlinks(r.path)
	if err != nil {
		return false, errors.Join(ErrStorageIntegrity, err)
	}
	return storageNamespaceExpected(canonical), nil
}

// ValidateObjectStore admits ordinary directories and preserves private
// admission for configured legacy stores only.
func (r *Root) ValidateObjectStore() error {
	configured, err := r.ConfiguredObjectStore()
	if err != nil {
		return err
	}
	if configured {
		return r.ValidatePrivate()
	}
	return nil
}

var ErrObjectFileContent = errors.New("object file conflicts with exact content")

// ObjectFileReceipt deliberately is not a BoundFileReceipt. It establishes
// exact verified bytes and checked closes, not directory-sync crash durability.
type ObjectFileReceipt struct {
	Selector, Digest string
	Bytes            uint64
}

// Synchronous package-test observation/failure boundary. Production uses nil.
// Tests using this hook must not run in parallel.
var testHookObjectFile func(string) error

func objectBoundary(ctx context.Context, stage string) error {
	if ctx == nil {
		return ErrBoundFilePolicy
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if testHookObjectFile != nil {
		if err := testHookObjectFile(stage); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func removeObjectStage(root *Root, name string) error {
	// Cleanup is attempted even after cancellation. An injected failure models
	// a filesystem remove failure and therefore leaves the staging name intact.
	if testHookObjectFile != nil {
		if err := testHookObjectFile("cleanup"); err != nil {
			return err
		}
	}
	return root.handle.Remove(name)
}

type objectStageReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r objectStageReader) Read(p []byte) (int, error) {
	if err := objectBoundary(r.ctx, "stage-read"); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

func objectName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\:") && filepath.IsLocal(name) && !StorageReservedSelector(name)
}
func ordinaryObjectRoot(root *Root) error {
	configured, err := root.ConfiguredObjectStore()
	if err != nil {
		return err
	}
	if configured {
		return ErrStorageIntegrity
	}
	return nil
}

// ReadObjectFileExactContext reads a regular flat object from the pinned root.
// The declared size is integrity, not an application quota. Symlinks are not
// object files. Readable modes and ordinary hard links are not privacy failures.
func ReadObjectFileExactContext(ctx context.Context, root *Root, name string, size int64) ([]byte, error) {
	return ReadObjectFileContext(ctx, root, name, size, 0)
}

// ReadObjectFileContext additionally enforces an elected positive byte limit;
// zero means no application limit. Exact size remains independently required.
func ReadObjectFileContext(ctx context.Context, root *Root, name string, size, limit int64) (out []byte, err error) {
	if err = objectBoundary(ctx, "read-start"); err != nil {
		return nil, err
	}
	if !objectName(name) || size < 0 || !validBoundPublicationSize(uint64(size)) {
		return nil, ErrBoundFilePolicy
	}
	if err = ordinaryObjectRoot(root); err != nil {
		return nil, err
	}
	before, err := root.handle.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, ErrBoundFilePolicy
	}
	f, err := root.handle.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, f.Close(), objectBoundary(ctx, "read-close"))
		if err != nil {
			out = nil
		}
	}()
	held, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !held.Mode().IsRegular() || !os.SameFile(before, held) {
		return nil, ErrBoundFilePolicy
	}
	if limit < 0 {
		return nil, ErrBoundFilePolicy
	}
	if limit > 0 && held.Size() > limit {
		return nil, ErrBoundFileLimit
	}
	if held.Size() != size {
		return nil, ErrBoundFileLength
	}
	var b bytes.Buffer
	buf := make([]byte, 32*1024)
	remaining := size + 1
	for remaining > 0 {
		if err = objectBoundary(ctx, "read-chunk"); err != nil {
			return nil, err
		}
		n, e := f.Read(buf[:min(int64(len(buf)), remaining)])
		if n > 0 {
			b.Write(buf[:n])
			remaining -= int64(n)
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
	if int64(b.Len()) != size {
		return nil, ErrBoundFileLength
	}
	if err = objectBoundary(ctx, "read-verified"); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// PublishObjectFileContext stages and checks complete bytes before Link. An
// existing name succeeds only after exact comparison. No replacement fallback,
// directory-sync claim, or rollback promise is made. Cleanup errors are fatal
// even when a complete final object remains installed.
func PublishObjectFileContext(ctx context.Context, root *Root, name string, raw []byte, verify func([]byte) error) (receipt *ObjectFileReceipt, err error) {
	if err = objectBoundary(ctx, "publish-start"); err != nil {
		return nil, err
	}
	if !objectName(name) || verify == nil || !validBoundPublicationSize(uint64(len(raw))) {
		return nil, ErrBoundFilePolicy
	}
	if err = ordinaryObjectRoot(root); err != nil {
		return nil, err
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	temp := ".object-stage-" + hex.EncodeToString(nonce[:])
	f, err := root.handle.OpenFile(temp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, err
	}
	closed, removed := false, false
	defer func() {
		if !closed {
			err = errors.Join(err, f.Close(), objectBoundary(ctx, "stage-close"))
		}
		if !removed {
			err = errors.Join(err, removeObjectStage(root, temp))
		}
		err = errors.Join(err, ctx.Err())
		if err != nil {
			receipt = nil
		}
	}()
	for rest := raw; len(rest) > 0; {
		if err = objectBoundary(ctx, "stage-write"); err != nil {
			return nil, err
		}
		n, e := f.Write(rest[:min(len(rest), 32*1024)])
		if e != nil {
			return nil, e
		}
		if n == 0 {
			return nil, io.ErrShortWrite
		}
		rest = rest[n:]
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	staged, err := io.ReadAll(io.LimitReader(objectStageReader{ctx: ctx, reader: f}, int64(len(raw))+1))
	if err != nil {
		return nil, err
	}
	if err = objectBoundary(ctx, "stage-verify"); err != nil {
		return nil, err
	}
	if !bytes.Equal(staged, raw) {
		return nil, ErrBoundFileLength
	}
	if err = verify(staged); err != nil {
		return nil, err
	}
	err = errors.Join(f.Close(), objectBoundary(ctx, "stage-close"))
	closed = true
	if err != nil {
		return nil, err
	}
	if err = objectBoundary(ctx, "before-link"); err != nil {
		return nil, err
	}
	err = root.handle.Link(temp, name)
	if err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if err = objectBoundary(ctx, "after-link"); err != nil {
		return nil, err
	}
	err = removeObjectStage(root, temp)
	removed = true
	if err != nil {
		return nil, err
	}
	got, err := ReadObjectFileExactContext(ctx, root, name, int64(len(raw)))
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(got, raw) || DigestForTest(got) != DigestForTest(raw) {
		return nil, ErrObjectFileContent
	}
	if err = verify(got); err != nil {
		return nil, err
	}
	if err = objectBoundary(ctx, "publish-verified"); err != nil {
		return nil, err
	}
	return &ObjectFileReceipt{Selector: name, Digest: DigestForTest(got), Bytes: uint64(len(got))}, nil
}
