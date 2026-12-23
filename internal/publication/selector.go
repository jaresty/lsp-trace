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
	storageExpected bool
	path            string
	file            *os.File
	handle          *os.Root
	info            os.FileInfo
}

// OpenRoot opens one cleaned absolute owner-only directory as a process-lifetime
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
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("publication root identity changed")
	}
	handle, err := os.OpenRoot(path)
	if err != nil {
		file.Close()
		return nil, err
	}
	handleInfo, err := handle.Stat(".")
	if err != nil || !os.SameFile(info, handleInfo) {
		handle.Close()
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("publication root identity changed")
	}
	// Classify canonical ancestry while the path is still bound to the admitted
	// directory identity. An ancestor alias must not hide a configured store;
	// retain that expectation even if its marker subsequently disappears.
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		handle.Close()
		file.Close()
		return nil, errors.Join(ErrStorageIntegrity, err)
	}
	canonicalInfo, err := os.Lstat(canonical)
	if err != nil || !os.SameFile(info, canonicalInfo) {
		handle.Close()
		file.Close()
		return nil, errors.Join(ErrStorageIntegrity, err)
	}
	expected := storageNamespaceExpected(path) || storageNamespaceExpected(canonical)
	return &Root{path: path, file: file, handle: handle, info: info, storageExpected: expected}, nil
}

func (r *Root) Close() error {
	if r == nil {
		return nil
	}
	var first error
	if r.handle != nil {
		first = r.handle.Close()
		r.handle = nil
	}
	if r.file != nil {
		if err := r.file.Close(); first == nil {
			first = err
		}
		r.file = nil
	}
	return first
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

func existingTarget(root *Root, selector string, distinguishAbsent bool) (*target, error) {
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
				current.Close()
			}
			if err != nil && distinguishAbsent && errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			return nil, errors.New("unsafe selector component")
		}
		child, err := current.OpenRoot(part)
		if err != nil {
			if owned {
				current.Close()
			}
			return nil, errors.New("unsafe selector component")
		}
		after, err := child.Stat(".")
		if err != nil || !os.SameFile(before, after) {
			child.Close()
			if owned {
				current.Close()
			}
			return nil, errors.New("selector component identity changed")
		}
		if owned {
			current.Close()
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
	Stage        string `json:"stage"`
	Code         string `json:"code"`
	Cleanup      bool   `json:"cleanup"`
	AtomicRename bool   `json:"atomic_rename"`
	Truncated    bool   `json:"truncated"`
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

// A completion failure withholds success, but cannot undo an already-known
// namespace install or erase the failure that preceded completion.
func withStorageCompletion(result Result, err error) Result {
	if err == nil {
		return result
	}
	committed := result.Receipt != nil || result.Failure != nil && result.Failure.AtomicRename
	return failure("storage", CodePublicationFailed, false, committed, errors.Join(result.Err(), err))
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

func safeTargetWithPathPolicy(root *Root, selector string, requirePathIdentity bool) (*target, error) {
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
					current.Close()
				}
				return nil, err
			}
			before, err = current.Lstat(part)
		}
		if err != nil || before.Mode()&os.ModeSymlink != 0 || !before.IsDir() || enforcePOSIXOwnerOnlyMode(runtime.GOOS) && before.Mode().Perm()&0077 != 0 {
			if owned {
				current.Close()
			}
			return nil, errors.New("unsafe selector component")
		}
		child, err := current.OpenRoot(part)
		if err != nil {
			if owned {
				current.Close()
			}
			return nil, errors.New("unsafe selector component")
		}
		after, err := child.Stat(".")
		if err != nil || !os.SameFile(before, after) {
			child.Close()
			if owned {
				current.Close()
			}
			return nil, errors.New("selector component identity changed")
		}
		if owned {
			current.Close()
		}
		current, owned = child, true
	}

	name := parts[len(parts)-1]
	if info, err := current.Lstat(name); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if owned {
			current.Close()
		}
		return nil, errors.New("unsafe final target")
	} else if err != nil && !os.IsNotExist(err) {
		if owned {
			current.Close()
		}
		return nil, err
	}
	parentInfo, err := current.Stat(".")
	if err != nil {
		if owned {
			current.Close()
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

func readPublished(parent *os.Root, name string, expectedLen uint64) ([]byte, error) {
	limit, err := publishedReadLimit(expectedLen)
	if err != nil {
		return nil, err
	}
	file, err := parent.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("published target is not a regular file")
	}
	return readPublishedBytes(file, limit)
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
// after readback and storage accounting, before returning a successful receipt.
// It cannot preempt filesystem calls. An installed immutable target may remain
// after cancellation; cancellation grants no rollback or root-close authority.
func (p *Publisher) PublishContext(ctx context.Context, req Request) (result Result) {
	installed := false
	cancelled := func() Result { return failure("context", CodePublicationFailed, false, installed, ctx.Err()) }
	if ctx.Err() != nil {
		return cancelled()
	}
	if StorageReservedSelector(req.Selector) {
		return failure("storage", CodePublicationFailed, true, false, ErrStorageIntegrity)
	}
	quota, err := reserveMaterializedStorage(ctx, req.Root, uint64(len(req.Bytes)))
	if err != nil {
		return failure("storage", CodePublicationFailed, true, false, err)
	}
	defer func() {
		// Account for installed orphan bytes even when success is withheld.
		result = withStorageCompletion(result, quota.Complete(installed))
		if ctx.Err() != nil {
			result = cancelled()
		}
	}()
	tracePublication(req, "ENTER", "START", true)
	if ctx.Err() != nil {
		return cancelled()
	}
	target, err := safeTarget(req.Root, req.Selector)
	if err != nil {
		tracePublication(req, "ROOT_NAMESPACE", "INVALID", false)
		tracePublication(req, "EXIT", "SELECTOR_REJECTED", false)
		return failure("selector", CodeOutputSelectorUnsafe, true, false, err)
	}
	tracePublication(req, "ROOT_NAMESPACE", "PRIVATE_DIRECTORY", true)
	defer target.close()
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
	tracePublication(req, "TEMP_CREATE", "CREATED", true)
	cleanup := false
	defer func() { _ = target.parent.Remove(tmpName) }()
	if ctx.Err() != nil {
		_ = tmp.Close()
		return cancelled()
	}
	if err = writeAll(tmp, req.Bytes); err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		cleanup = target.parent.Remove(tmpName) == nil
		tracePublication(req, "TEMP_SYNC_CLOSE", "FAILED", false)
		tracePublication(req, "EXIT", "STAGE_FAILED", false)
		return failure("stage", CodePublicationFailed, cleanup, false, err)
	}
	tracePublication(req, "TEMP_SYNC_CLOSE", "SYNCED_CLOSED", true)
	tracePublication(req, "RENAME", "NOT_USED", true)
	if ctx.Err() != nil {
		return cancelled()
	}

	// A component-relative hard-link install is the available atomic no-replace
	// namespace primitive. Removing the private sibling after success does not
	// change the published inode or imply directory-entry crash durability.
	if err = target.parent.Link(tmpName, target.name); err != nil {
		cleanup = target.parent.Remove(tmpName) == nil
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
	cleanup = target.parent.Remove(tmpName) == nil
	_ = cleanup // post-install cleanup cannot change the committed outcome
	persisted, err := readPublished(target.parent, target.name, uint64(len(req.Bytes)))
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
	tracePublication(req, "EXIT", "PUBLISHED", true)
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
