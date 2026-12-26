package publication

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/text/unicode/norm"
)

const (
	CodeOutputSelectorUnsafe = "OUTPUT_SELECTOR_UNSAFE"
	CodePublicationFailed    = "PUBLICATION_FAILED"
	CodeTargetExists         = "TARGET_EXISTS"
	CodeOperationTerminal    = "OPERATION_TERMINAL"
	PublicationMechanism     = "atomic_no_replace"
)

var ErrOperationTerminal = errors.New("operation already terminal")

// Narrow attribution: identity, closed-handle and IO failures are not privacy failures.
var ErrRootPrivacy = errors.New("publication root must be a private owner-only directory")
var ErrRootOwner = errors.New("publication root must be owned by the current effective user")

type Root struct {
	storageObserved atomic.Bool
	path            string
	file            *os.File
	handle          *os.Root
	info            os.FileInfo
}

// OpenRoot opens one cleaned absolute directory as a process-lifetime
// publication capability. Relative and symlink roots are rejected rather than
// converted into ambient filesystem authority.
func OpenRoot(path string) (*Root, error) {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("publication root must be a cleaned absolute path")
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("publication root is not a no-follow directory")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !os.SameFile(before, info) {
		return nil, errors.Join(err, errors.New("publication root identity changed"), file.Close())
	}
	handle, err := os.OpenRoot(path)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	handleInfo, err := handle.Stat(".")
	if err != nil || !os.SameFile(info, handleInfo) {
		return nil, errors.Join(err, errors.New("publication root identity changed"), handle.Close(), file.Close())
	}
	// Classify canonical ancestry while the path is still bound to the admitted
	// directory identity. An ancestor alias must not hide a configured store;
	// retain that expectation even if its marker subsequently disappears.
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, errors.Join(ErrBoundFilePolicy, err, handle.Close(), file.Close())
	}
	canonicalInfo, err := os.Lstat(canonical)
	if err != nil || !os.SameFile(info, canonicalInfo) {
		return nil, errors.Join(ErrBoundFilePolicy, err, handle.Close(), file.Close())
	}
	r := &Root{path: path, file: file, handle: handle, info: info}
	if err := RefuseStrictStorage(r); err != nil {
		var policy *StoragePolicyError
		if errors.As(err, &policy) {
			policy.beforeEffects = true
		}
		return nil, errors.Join(err, r.Close())
	}
	return r, nil
}

func (r *Root) Close() error {
	if r == nil {
		return nil
	}
	var handleErr, fileErr error
	if r.handle != nil {
		handleErr = r.handle.Close()
		r.handle = nil
	}
	if r.file != nil {
		fileErr = r.file.Close()
		r.file = nil
	}
	return errors.Join(handleErr, fileErr)
}

func (r *Root) Path() string {
	if r == nil {
		return ""
	}
	return r.path
}

// ValidatePrivate verifies privacy against the identity pinned by OpenRoot.
// It deliberately does not consult r.path: callers retain the opened directory
// capability even if an attacker later substitutes the pathname.
func (r *Root) ValidatePrivate() error {
	if r == nil || r.file == nil || r.info == nil {
		return errors.New("publication root is closed")
	}
	info, err := r.file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(r.info, info) {
		return errors.New("publication root descriptor identity changed")
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return ErrRootPrivacy
	}
	return validateRootOwner(info)
}

// ReadSelector reads one bounded regular file beneath the pinned root without
// following symlinks or creating selector components.
func (r *Root) ReadSelector(selector string, limit int64) ([]byte, error) {
	return r.readSelector(selector, limit, false)
}

// ReadSelectorWithAbsence is the narrow CAS-preflight variant of ReadSelector.
// It preserves os.ErrNotExist when any selector component is confirmed absent;
// every other unsafe, unreadable, or malformed path still fails closed.
func (r *Root) ReadSelectorWithAbsence(selector string, limit int64) ([]byte, error) {
	return r.readSelector(selector, limit, true)
}

func (r *Root) readSelector(selector string, limit int64, distinguishAbsent bool) ([]byte, error) {
	if limit < 1 {
		return nil, errors.New("positive selector byte limit required")
	}
	target, err := existingTarget(r, selector, distinguishAbsent)
	if err != nil {
		return nil, err
	}
	defer target.close()
	before, err := target.parent.Lstat(target.name)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.Mode().IsRegular() {
		return nil, errors.New("no-follow regular selector required")
	}
	file, err := target.parent.Open(target.name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || after.Size() > limit {
		return nil, errors.New("selector identity or byte limit invalid")
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("selector byte limit invalid")
	}
	return raw, nil
}

func existingTarget(root *Root, selector string, distinguishAbsent bool, checkedClose ...func(*os.Root) error) (out *target, returnErr error) {
	var cleanupErr error
	closeParent := func(r *os.Root) {
		if len(checkedClose) == 0 {
			_ = r.Close()
			return
		}
		cleanupErr = errors.Join(cleanupErr, checkedClose[0](r))
	}
	defer func() {
		if cleanupErr != nil {
			if out != nil && out.owned {
				closeParent(out.parent)
			}
			out = nil
			returnErr = errors.Join(returnErr, cleanupErr)
		}
	}()
	if root == nil || root.file == nil || root.handle == nil || selector == "" || strings.IndexByte(selector, 0) >= 0 || filepath.IsAbs(selector) || !filepath.IsLocal(selector) {
		return nil, errors.New("unsafe selector")
	}
	parts, err := selectorPathParts(runtime.GOOS, selector)
	if err != nil {
		return nil, err
	}
	current := root.handle
	owned := false
	for _, part := range parts[:len(parts)-1] {
		before, err := current.Lstat(part)
		if err != nil || before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
			if owned {
				closeParent(current)
			}
			if err != nil && distinguishAbsent && errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			return nil, errors.New("unsafe selector component")
		}
		child, err := current.OpenRoot(part)
		if err != nil {
			if owned {
				closeParent(current)
			}
			return nil, errors.New("unsafe selector component")
		}
		after, err := child.Stat(".")
		if err != nil || !os.SameFile(before, after) {
			closeParent(child)
			if owned {
				closeParent(current)
			}
			return nil, errors.New("selector component identity changed")
		}
		if owned {
			closeParent(current)
		}
		if cleanupErr != nil {
			closeParent(child)
			return nil, cleanupErr
		}
		current, owned = child, true
	}
	return &target{parent: current, owned: owned, name: parts[len(parts)-1]}, nil
}

type TraceEvent struct {
	Stage  string
	Reason string
	OK     bool
}

type Request struct {
	Root             *Root
	Selector         string
	Bytes            []byte
	ArtifactSchemaID string
	Trace            func(TraceEvent)
}

func tracePublication(req Request, stage, reason string, ok bool) {
	if req.Trace != nil {
		req.Trace(TraceEvent{Stage: stage, Reason: reason, OK: ok})
	}
}

type Receipt struct {
	Digest               string `json:"artifact_digest"`
	ByteLength           uint64 `json:"artifact_byte_length"`
	ArtifactSchemaID     string `json:"artifact_schema_id"`
	PublicationMechanism string `json:"publication_mechanism"`
	Generation           string `json:"generation,omitempty"`
	VerificationSelector string `json:"verification_selector,omitempty"`
}

type Failure struct {
	Stage   string `json:"stage"`
	Code    string `json:"code"`
	Cleanup bool   `json:"cleanup"`
	// AtomicRename is the legacy wire name for known final installation.
	// Immutable publication uses Link, not Rename; this is not a durability claim.
	AtomicRename bool `json:"atomic_rename"`
	Truncated    bool `json:"truncated"`
	cause        error
}

func (f *Failure) Error() string {
	if f == nil {
		return ""
	}
	return f.Code
}

func (f *Failure) Unwrap() error {
	if f == nil {
		return nil
	}
	return f.cause
}

type PartialVerifiedGeneration struct {
	Generation        string
	ArtifactCommitted bool
	ReceiptCommitted  bool
	SelectorCommitted bool
}

type Result struct {
	Receipt *Receipt
	Failure *Failure
	Partial *PartialVerifiedGeneration
}

func (r Result) Err() error {
	if r.Failure != nil {
		return r.Failure
	}
	return nil
}

type Publisher struct{}

func NewPublisher() *Publisher { return &Publisher{} }

var targetLocks sync.Map

func targetLock(key string) *sync.Mutex {
	value, _ := targetLocks.LoadOrStore(key, &sync.Mutex{})
	return value.(*sync.Mutex)
}

func failure(stage, code string, cleanup, renamed bool, cause error) Result {
	return Result{Failure: &Failure{Stage: stage, Code: code, Cleanup: cleanup, AtomicRename: renamed, cause: cause}}
}

type target struct {
	parent *os.Root
	owned  bool
	name   string
	key    string
}

func (t *target) close() {
	if t != nil && t.owned && t.parent != nil {
		_ = t.parent.Close()
	}
}

func safeTarget(root *Root, selector string) (*target, error) {
	return safeTargetWithPathPolicy(root, selector, true)
}

func capabilityTarget(root *Root, selector string) (*target, error) {
	return safeTargetWithPathPolicy(root, selector, false)
}

func safeTargetWithPathPolicy(root *Root, selector string, requirePathIdentity bool, checkedClose ...func(*os.Root) error) (out *target, returnErr error) {
	// Only ordinary immutable publication elects checked acquisition cleanup.
	// Capability/private callers retain their existing behavior.
	var cleanupErr error
	closeParent := func(r *os.Root) {
		if len(checkedClose) == 0 {
			_ = r.Close()
			return
		}
		cleanupErr = errors.Join(cleanupErr, checkedClose[0](r))
	}
	defer func() {
		if cleanupErr != nil {
			if out != nil && out.owned {
				closeParent(out.parent)
			}
			out = nil
			returnErr = errors.Join(returnErr, cleanupErr)
		}
	}()
	if root == nil || root.file == nil || root.handle == nil || selector == "" || strings.IndexByte(selector, 0) >= 0 || filepath.IsAbs(selector) || !filepath.IsLocal(selector) {
		return nil, errors.New("unsafe selector")
	}
	parts, err := selectorPathParts(runtime.GOOS, selector)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.ContainsRune(part, filepath.Separator) {
			return nil, errors.New("unsafe selector component")
		}
	}
	if requirePathIdentity {
		currentPathInfo, err := os.Lstat(root.path)
		if err != nil || !os.SameFile(root.info, currentPathInfo) {
			return nil, errors.New("root identity changed")
		}
	}
	handleInfo, err := root.handle.Stat(".")
	if err != nil || !os.SameFile(root.info, handleInfo) {
		return nil, errors.New("root identity changed")
	}

	current := root.handle
	owned := false
	for _, part := range parts[:len(parts)-1] {
		before, err := current.Lstat(part)
		if os.IsNotExist(err) {
			if err := current.Mkdir(part, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				if owned {
					closeParent(current)
				}
				return nil, err
			}
			before, err = current.Lstat(part)
		}
		if err != nil || before.Mode()&os.ModeSymlink != 0 || !before.IsDir() || enforcePOSIXOwnerOnlyMode(runtime.GOOS) && before.Mode().Perm()&0077 != 0 {
			if owned {
				closeParent(current)
			}
			if len(checkedClose) == 0 {
				return nil, errors.New("unsafe selector component")
			}
			return nil, errors.Join(errors.New("unsafe selector component"), err)
		}
		child, err := current.OpenRoot(part)
		if err != nil {
			if owned {
				closeParent(current)
			}
			if len(checkedClose) == 0 {
				return nil, errors.New("unsafe selector component")
			}
			return nil, errors.Join(errors.New("unsafe selector component"), err)
		}
		after, err := child.Stat(".")
		if err != nil || !os.SameFile(before, after) {
			closeParent(child)
			if owned {
				closeParent(current)
			}
			if len(checkedClose) == 0 {
				return nil, errors.New("selector component identity changed")
			}
			return nil, errors.Join(errors.New("selector component identity changed"), err)
		}
		if owned {
			closeParent(current)
		}
		if cleanupErr != nil {
			closeParent(child)
			return nil, cleanupErr
		}
		current, owned = child, true
	}

	name := parts[len(parts)-1]
	if info, err := current.Lstat(name); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if owned {
			closeParent(current)
		}
		return nil, errors.New("unsafe final target")
	} else if err != nil && !os.IsNotExist(err) {
		if owned {
			closeParent(current)
		}
		return nil, err
	}
	parentInfo, err := current.Stat(".")
	if err != nil {
		if owned {
			closeParent(current)
		}
		return nil, err
	}
	return &target{parent: current, owned: owned, name: name, key: targetLockKey(parentInfo, name)}, nil
}

func targetLockKey(parentInfo os.FileInfo, name string) string {
	// Full Stat_t formatting includes mutable directory size/timestamps. A
	// publication itself can change those fields before a concurrent removal
	// tries to acquire the same lock. Use stable device/inode where exposed;
	// on platforms without them, conservatively serialize by final name.
	if parentInfo != nil {
		raw := parentInfo.Sys()
		v := reflect.ValueOf(raw)
		if v.IsValid() && v.Kind() == reflect.Pointer && !v.IsNil() {
			v = v.Elem()
		}
		if v.IsValid() && v.Kind() == reflect.Struct {
			dev, ino := v.FieldByName("Dev"), v.FieldByName("Ino")
			if dev.IsValid() && ino.IsValid() && dev.CanInterface() && ino.CanInterface() {
				return fmt.Sprintf("%T:%v:%v:%s", raw, dev.Interface(), ino.Interface(), canonicalFinalComponent(name))
			}
		}
	}
	return "conservative-global:" + canonicalFinalComponent(name)
}

func canonicalFinalComponent(name string) string {
	name = norm.NFC.String(name)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.ToLower(name)
	}
	return name
}

func enforcePOSIXOwnerOnlyMode(goos string) bool {
	return goos != "windows"
}

func selectorPathParts(goos, selector string) ([]string, error) {
	if goos == "windows" && strings.Contains(selector, `\`) {
		return nil, errors.New("unsafe selector component")
	}
	if path.Clean(selector) != selector {
		return nil, errors.New("selector is not normalized")
	}
	return strings.Split(selector, "/"), nil
}

func writeAll(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(data) {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

// publishedReadLimit admits a one-byte mismatch sentinel before any file is opened.
func publishedReadLimit(expectedLen uint64) (int64, error) {
	maxInt := uint64(^uint(0) >> 1)
	if expectedLen >= maxInt || expectedLen >= uint64(1<<63-1) {
		return 0, errors.New("published reread length is not representable")
	}
	return int64(expectedLen + 1), nil
}

// readPublishedBytes bounds actual reader consumption, not just the returned slice.
func readPublishedBytes(reader io.Reader, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(reader, limit))
}

// immutablePublicationOps is invocation-local fault injection for package tests.
// Production uses the zero value: actual handles and filesystem operations only.
// It is not an exported filesystem abstraction or a global policy hook.
type immutablePublicationOps struct {
	closeFile func(*os.File) error
	closeRoot func(*os.Root) error
	remove    func(*os.Root, string) error
	link      func(*os.Root, string, string) error
	reader    func(*os.File) io.Reader
	trace     func(string, TraceEvent)
}

type immutableCloseError struct{ cause error }

func (e *immutableCloseError) Error() string { return e.cause.Error() }
func (e *immutableCloseError) Unwrap() error { return e.cause }
func checkedImmutableClose(err error) error {
	if err != nil {
		return &immutableCloseError{cause: err}
	}
	return nil
}
func (o immutablePublicationOps) closeData(f *os.File) error {
	if o.closeFile != nil {
		return checkedImmutableClose(o.closeFile(f))
	}
	return checkedImmutableClose(f.Close())
}
func (o immutablePublicationOps) closeParent(r *os.Root) error {
	if o.closeRoot != nil {
		return checkedImmutableClose(o.closeRoot(r))
	}
	return checkedImmutableClose(r.Close())
}

type immutableContextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r immutableContextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.r.Read(p[:min(len(p), 32*1024)])
	if cancelErr := r.ctx.Err(); cancelErr != nil {
		err = errors.Join(err, cancelErr)
	}
	return n, err
}
func (o immutablePublicationOps) removeStage(r *os.Root, name string) error {
	if o.remove != nil {
		return o.remove(r, name)
	}
	return r.Remove(name)
}
func (o immutablePublicationOps) install(r *os.Root, stage, name string) error {
	if o.link != nil {
		return o.link(r, stage, name)
	}
	return r.Link(stage, name)
}
func (o immutablePublicationOps) readFrom(f *os.File) io.Reader {
	if o.reader != nil {
		return o.reader(f)
	}
	return f
}

func readPublished(parent *os.Root, name string, expectedLen uint64) ([]byte, error) {
	return readPublishedContext(context.Background(), parent, name, expectedLen, immutablePublicationOps{})
}

func readPublishedContext(ctx context.Context, parent *os.Root, name string, expectedLen uint64, ops immutablePublicationOps) (raw []byte, err error) {
	if err = storageContextError(ctx); err != nil {
		return nil, err
	}
	limit, err := publishedReadLimit(expectedLen)
	if err != nil {
		return nil, err
	}
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, errors.New("published target is not a regular file")
	}
	file, err := parent.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, ops.closeData(file), ctx.Err())
		if err != nil {
			raw = nil
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("published target is not a regular file")
	}
	if !os.SameFile(before, info) {
		return nil, errors.New("published target identity changed")
	}
	return readPublishedBytes(immutableContextReader{ctx: ctx, r: ops.readFrom(file)}, limit)
}

func createTemporarySibling(parent *os.Root) (*os.File, string, error) {
	for attempt := 0; attempt < 32; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, "", err
		}
		name := ".lsp-trace-publication-" + hex.EncodeToString(random[:])
		file, err := parent.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return file, name, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("temporary sibling collision limit reached")
}

func (p *Publisher) Publish(req Request) Result {
	return p.PublishContext(context.Background(), req)
}

// PublishContext observes cancellation at publication boundaries and once more
// after readback and owned cleanup, before returning a successful receipt.
// It cannot preempt filesystem calls. An installed immutable target may remain
// after cancellation; cancellation grants no rollback or root-close authority.
func (p *Publisher) PublishContext(ctx context.Context, req Request) Result {
	return p.publishContext(ctx, req, immutablePublicationOps{})
}

func (p *Publisher) publishContext(ctx context.Context, req Request, ops immutablePublicationOps) (result Result) {
	if err := storageContextError(ctx); err != nil {
		return failure("context", CodePublicationFailed, true, false, err)
	}
	if ops.trace != nil {
		trace := req.Trace
		req.Trace = func(e TraceEvent) {
			if trace != nil {
				trace(e)
			}
			ops.trace(req.Selector, e)
		}
	}
	installed := false
	cancelled := func() Result { return failure("context", CodePublicationFailed, false, installed, ctx.Err()) }
	if StorageReservedSelector(req.Selector) {
		return failure("storage", CodePublicationFailed, true, false, ErrBoundFilePolicy)
	}
	if err := RefuseStrictStorage(req.Root); err != nil {
		return failure("storage", CodePublicationFailed, true, false, err)
	}
	var ownedParent *os.Root
	var stage *os.File
	var stageName string
	var stageParent *os.Root
	var cleanupErr error
	removeStage := func() {
		if stageName != "" {
			cleanupErr = errors.Join(cleanupErr, ops.removeStage(stageParent, stageName))
			stageName = "" // attempt only once; failure remains owned residue, not retry authority
		}
	}
	defer func() {
		if stage != nil {
			cleanupErr = errors.Join(cleanupErr, ops.closeData(stage))
		}
		removeStage()
		if ownedParent != nil {
			cleanupErr = errors.Join(cleanupErr, ops.closeParent(ownedParent))
		}
		late := errors.Join(cleanupErr, ctx.Err())
		if result.Failure != nil {
			result.Failure.cause = errors.Join(result.Failure.cause, late)
			var closeFailure *immutableCloseError
			result.Failure.Cleanup = cleanupErr == nil && !errors.As(result.Failure.cause, &closeFailure)
			result.Failure.AtomicRename = installed
		} else if late != nil {
			stage := "context"
			if cleanupErr != nil {
				stage = "cleanup"
			}
			result = failure(stage, CodePublicationFailed, cleanupErr == nil, installed, late)
		}
		if result.Failure == nil {
			tracePublication(req, "EXIT", "PUBLISHED", true)
			if err := ctx.Err(); err != nil {
				result = failure("context", CodePublicationFailed, true, installed, err)
			}
		}
	}()
	tracePublication(req, "ENTER", "START", true)
	if ctx.Err() != nil {
		return cancelled()
	}
	target, err := safeTargetWithPathPolicy(req.Root, req.Selector, true, ops.closeParent)
	if err != nil {
		tracePublication(req, "ROOT_NAMESPACE", "INVALID", false)
		tracePublication(req, "EXIT", "SELECTOR_REJECTED", false)
		return failure("selector", CodeOutputSelectorUnsafe, true, false, err)
	}
	tracePublication(req, "ROOT_NAMESPACE", "PRIVATE_DIRECTORY", true)
	if target.owned {
		ownedParent = target.parent
	}
	lock := targetLock(target.key)
	lock.Lock()
	defer lock.Unlock()
	if ctx.Err() != nil {
		return cancelled()
	}

	if info, err := target.parent.Lstat(target.name); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			tracePublication(req, "TARGET", "UNSAFE", false)
			tracePublication(req, "EXIT", "SELECTOR_REJECTED", false)
			return failure("selector", CodeOutputSelectorUnsafe, true, false, errors.New("unsafe final target"))
		}
		tracePublication(req, "TARGET", "EXISTS", true)
		tracePublication(req, "EXIT", "TARGET_EXISTS", false)
		return failure("install", CodeTargetExists, true, false, os.ErrExist)
	} else if !os.IsNotExist(err) {
		tracePublication(req, "TARGET", "STAT_FAILED", false)
		tracePublication(req, "EXIT", "INSTALL_FAILED", false)
		return failure("install", CodePublicationFailed, true, false, err)
	}
	tracePublication(req, "TARGET", "ABSENT", true)
	if ctx.Err() != nil {
		return cancelled()
	}

	tmp, tmpName, err := createTemporarySibling(target.parent)
	if err != nil {
		tracePublication(req, "TEMP_CREATE", "FAILED", false)
		tracePublication(req, "EXIT", "STAGE_FAILED", false)
		return failure("stage", CodePublicationFailed, false, false, err)
	}
	stage, stageName, stageParent = tmp, tmpName, target.parent
	tracePublication(req, "TEMP_CREATE", "CREATED", true)
	if ctx.Err() != nil {
		return cancelled()
	}
	for rest := req.Bytes; len(rest) > 0; {
		if err = ctx.Err(); err != nil {
			break
		}
		n := min(len(rest), 32*1024)
		if err = writeAll(tmp, rest[:n]); err != nil {
			break
		}
		rest = rest[n:]
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = tmp.Sync()
	}
	err = errors.Join(err, ops.closeData(tmp))
	stage = nil
	if err != nil {
		tracePublication(req, "TEMP_SYNC_CLOSE", "FAILED", false)
		tracePublication(req, "EXIT", "STAGE_FAILED", false)
		return failure("stage", CodePublicationFailed, false, false, err)
	}
	tracePublication(req, "TEMP_SYNC_CLOSE", "SYNCED_CLOSED", true)
	tracePublication(req, "RENAME", "NOT_USED", true)
	if ctx.Err() != nil {
		return cancelled()
	}

	// A component-relative hard-link install is the available atomic no-replace
	// namespace primitive. Removing the private sibling after success does not
	// change the published inode or imply directory-entry crash durability.
	if err = ops.install(target.parent, tmpName, target.name); err != nil {
		removeStage()
		cleanup := cleanupErr == nil
		if errors.Is(err, os.ErrExist) {
			tracePublication(req, "NO_REPLACE", "TARGET_EXISTS", false)
			tracePublication(req, "EXIT", "TARGET_EXISTS", false)
			return failure("install", CodeTargetExists, cleanup, false, err)
		}
		tracePublication(req, "NO_REPLACE", "HARD_LINK_FAILED", false)
		tracePublication(req, "EXIT", "INSTALL_FAILED", false)
		return failure("install", CodePublicationFailed, cleanup, false, err)
	}
	installed = true
	tracePublication(req, "NO_REPLACE", "HARD_LINK_INSTALLED", true)
	if ctx.Err() != nil {
		return cancelled()
	}
	removeStage()
	cleanup := cleanupErr == nil
	persisted, err := readPublishedContext(ctx, target.parent, target.name, uint64(len(req.Bytes)), ops)
	if err != nil {
		tracePublication(req, "REREAD_EQUAL", "REREAD_FAILED", false)
		tracePublication(req, "EXIT", "REREAD_FAILED", false)
		return failure("reread", CodePublicationFailed, cleanup, true, err)
	}
	if !bytes.Equal(persisted, req.Bytes) {
		tracePublication(req, "REREAD_EQUAL", "NOT_EQUAL", false)
		tracePublication(req, "EXIT", "REREAD_MISMATCH", false)
		return failure("reread", CodePublicationFailed, cleanup, true, errors.New("published exact bytes mismatch"))
	}
	tracePublication(req, "REREAD_EQUAL", "EQUAL", true)
	if ctx.Err() != nil {
		return cancelled()
	}
	sum := sha256.Sum256(persisted)
	result = Result{Receipt: &Receipt{
		Digest: "sha256:" + hex.EncodeToString(sum[:]), ByteLength: uint64(len(persisted)),
		ArtifactSchemaID: req.ArtifactSchemaID, PublicationMechanism: PublicationMechanism,
	}}
	return result
}

type Operation struct {
	mu       sync.Mutex
	p        *Publisher
	request  Request
	terminal bool
}

func NewOperation(p *Publisher, request Request) *Operation {
	return &Operation{p: p, request: request}
}

func (o *Operation) Publish() Result {
	return o.PublishContext(context.Background())
}

func (o *Operation) PublishContext(ctx context.Context) Result {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.terminal {
		return failure("arbitration", CodeOperationTerminal, true, false, ErrOperationTerminal)
	}
	o.terminal = true
	return o.p.PublishContext(ctx, o.request)
}
