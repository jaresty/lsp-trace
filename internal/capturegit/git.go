// Package capturegit owns the experimental capture's local, read-only Git boundary.
// It never supplies a working-tree file as source and never fetches or pins objects.
package capturegit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"lsp-trace/internal/fileuri"
)

const Version = "lsp-trace.capture-git.v1"

type Repository struct {
	Version            string
	Root               string
	GitDir             string
	CommonDir          string
	Workspace          string
	RequestedWorkspace string
	Prefix             string
	ObjectFormat       string
	Commit             string
}
type Observation struct {
	Repository     *Repository
	Status         string // clean, failed, unavailable
	Diagnostic     string
	MaskingClear   bool
	TrackedChecked bool
	TrackedStatus  []byte
}
type Entry struct{ Path, Mode, OID, Kind string }
type Source struct {
	Path, Mode, Blob, Digest string
	ByteLength               uint64
}

func Digest(raw []byte) string { h := sha256.Sum256(raw); return "sha256:" + hex.EncodeToString(h[:]) }
func OID(format, value string) bool {
	n := 40
	if format == "sha256" {
		n = 64
	} else if format != "sha1" {
		return false
	}
	if len(value) != n {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func canonical(p string) (string, error) {
	p, e := filepath.Abs(p)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(p)
}
func Environment() []string {
	var out []string
	for _, v := range os.Environ() {
		k, _, _ := strings.Cut(v, "=")
		if !strings.HasPrefix(strings.ToUpper(k), "GIT_") {
			out = append(out, v)
		}
	}
	return append(out, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_ATTR_NOSYSTEM=1", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0", "GIT_PROTOCOL_FROM_USER=0", "GIT_ALLOW_PROTOCOL=", "GIT_LITERAL_PATHSPECS=1")
}
func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runInput(ctx, dir, nil, args...)
}

// runInput owns one finite command. Output closes the input copy and completes
// Wait before returning, including on cancellation; no batch process is retained.
func runInput(ctx context.Context, dir string, input io.Reader, args ...string) ([]byte, error) {
	if ctx == nil {
		return nil, errors.New("capturegit: context required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	command, err := exec.LookPath("git")
	if err != nil {
		return nil, fmt.Errorf("capturegit: git unavailable: %w", err)
	}
	prefix := []string{"--no-optional-locks", "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "protocol.allow=never", "-c", "core.pager=cat", "-C", dir}
	cmd := exec.CommandContext(ctx, command, append(prefix, args...)...)
	cmd.Env = Environment()
	cmd.Stdin = input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	raw, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("capturegit: %s failed: %w", args[0], err)
	}
	return raw, nil
}
func value(ctx context.Context, dir string, args ...string) (string, error) {
	b, e := run(ctx, dir, args...)
	return strings.TrimSpace(string(b)), e
}
func safe(ctx context.Context, dir, common string) error {
	raw, err := run(ctx, dir, "config", "--includes", "--null", "--list")
	if err != nil {
		return err
	}
	for _, v := range bytes.Split(raw, []byte{0}) {
		key, val, _ := strings.Cut(string(v), "\n")
		key = strings.ToLower(key)
		if strings.HasPrefix(key, "filter.") || key == "extensions.partialclone" || strings.HasSuffix(key, ".promisor") && val != "false" {
			return fmt.Errorf("capturegit: unsupported acquisition-capable configuration %s", key)
		}
	}
	raw, err = os.ReadFile(filepath.Join(common, "objects", "info", "alternates"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if len(bytes.TrimSpace(raw)) != 0 {
		return errors.New("capturegit: unsupported alternate object database")
	}
	return nil
}
func locate(ctx context.Context, workspace string, head bool) (Repository, error) {
	var r Repository
	r.Version = Version
	r.RequestedWorkspace = filepath.Clean(workspace)
	w, err := canonical(workspace)
	if err != nil {
		return r, err
	}
	r.Workspace = w
	root, err := value(ctx, w, "rev-parse", "--show-toplevel")
	if err != nil {
		return r, err
	}
	r.Root, err = canonical(root)
	if err != nil {
		return r, err
	}
	r.GitDir, err = value(ctx, w, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return r, err
	}
	r.GitDir, err = canonical(r.GitDir)
	if err != nil {
		return r, err
	}
	common, err := value(ctx, w, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return r, err
	}
	r.CommonDir, err = canonical(common)
	if err != nil {
		return r, err
	}
	rel, err := filepath.Rel(r.Root, w)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return r, errors.New("capturegit: workspace outside repository")
	}
	r.Prefix = filepath.ToSlash(rel)
	if err = safe(ctx, r.Root, r.CommonDir); err != nil {
		return r, err
	}
	r.ObjectFormat, err = value(ctx, r.Root, "rev-parse", "--show-object-format")
	if err != nil {
		return r, err
	}
	if head {
		r.Commit, err = value(ctx, r.Root, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return r, err
		}
		if !OID(r.ObjectFormat, r.Commit) {
			return r, errors.New("capturegit: unsupported object identity")
		}
		typ, e := value(ctx, r.Root, "cat-file", "-t", r.Commit)
		if e != nil {
			return r, e
		}
		if typ != "commit" {
			return r, errors.New("capturegit: HEAD is not a commit")
		}
	}
	if r.GitDir == r.CommonDir && filepath.Join(r.Root, ".git") != r.GitDir {
		return r, errors.New("capturegit: unsupported separate Git directory layout")
	}
	return r, nil
}
func Observe(ctx context.Context, workspace string) (Observation, error) {
	o := Observation{Status: "unavailable"}
	r, err := locate(ctx, workspace, true)
	if err == nil {
		o.Repository = &r
		var flags []byte
		flags, err = run(ctx, r.Root, "ls-files", "-v", "-z")
		if err == nil {
			for _, row := range bytes.Split(flags, []byte{0}) {
				if len(row) > 0 && (row[0] == 'S' || row[0] >= 'a' && row[0] <= 'z') {
					err = errors.New("capturegit: unsupported masking index flags")
					break
				}
			}
		}
		if err == nil {
			o.MaskingClear = true
			var status []byte
			// Nested worktree contents are outside this repository's admission.
			// "dirty" avoids their filters/untracked scans but retains gitlink HEAD changes.
			status, err = run(ctx, r.Root, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--ignore-submodules=dirty")
			if err == nil {
				o.TrackedChecked = true
				o.TrackedStatus = append([]byte(nil), status...)
			}
			if err == nil && len(status) != 0 {
				err = errors.New("capturegit: tracked files differ from HEAD")
			}
		}
		if err != nil {
			o.Status = "failed"
		} else {
			o.Status = "clean"
		}
	}
	if err != nil {
		o.Diagnostic = err.Error()
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			o.Status = "unavailable"
		}
	}
	return o, err
}
func Check(ctx context.Context, r Repository) (Observation, error) {
	o, err := Observe(ctx, r.RequestedWorkspace)
	if err == nil && !reflect.DeepEqual(o.Repository, &r) {
		err = errors.New("capturegit: repository identity or HEAD changed")
		o.Status = "failed"
		o.Diagnostic = err.Error()
	}
	return o, err
}
func ValidateRepository(r Repository) error {
	if r.Version != Version || !filepath.IsAbs(r.Root) || filepath.Clean(r.Root) != r.Root || !filepath.IsAbs(r.GitDir) || filepath.Clean(r.GitDir) != r.GitDir || !filepath.IsAbs(r.CommonDir) || filepath.Clean(r.CommonDir) != r.CommonDir || !filepath.IsAbs(r.Workspace) || !filepath.IsAbs(r.RequestedWorkspace) || !OID(r.ObjectFormat, r.Commit) || (r.Prefix != "." && !fileuri.RetainedRelativePath(r.Prefix)) || filepath.Join(r.Root, filepath.FromSlash(r.Prefix)) != r.Workspace {
		return errors.New("capturegit: invalid repository binding")
	}
	return nil
}
func ValidateSource(r Repository, s Source) error {
	if err := ValidateRepository(r); err != nil {
		return err
	}
	if !fileuri.RetainedRelativePath(s.Path) || !OID(r.ObjectFormat, s.Blob) || (s.Mode != "100644" && s.Mode != "100755") || len(s.Digest) != 71 || !strings.HasPrefix(s.Digest, "sha256:") {
		return errors.New("capturegit: invalid source binding")
	}
	if _, err := hex.DecodeString(s.Digest[7:]); err != nil || strings.ToLower(s.Digest) != s.Digest {
		return errors.New("capturegit: invalid digest")
	}
	return nil
}
func Entries(ctx context.Context, r Repository) ([]Entry, error) { return entriesAt(ctx, r, nil) }
func entriesAt(ctx context.Context, r Repository, paths []string) ([]Entry, error) {
	if err := ValidateRepository(r); err != nil {
		return nil, err
	}
	if err := verifyCommitType(ctx, r); err != nil {
		return nil, err
	}
	return treeEntriesAt(ctx, r, paths)
}
func verifyCommitType(ctx context.Context, r Repository) error {
	typeRaw, err := readRepository(ctx, r, "cat-file", "-t", r.Commit)
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(typeRaw)) != "commit" {
		return errors.New("capturegit: expected commit object")
	}
	return nil
}

// treeEntriesAt requires a validated repository and a commit-type observation.
// ReadScope may supply its historical observation; entriesAt always checks anew.
func treeEntriesAt(ctx context.Context, r Repository, paths []string) ([]Entry, error) {
	args := []string{"ls-tree", "-r", "-z", "--full-tree", r.Commit}
	if len(paths) != 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	raw, err := readRepository(ctx, r, args...)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, row := range bytes.Split(raw, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(row), "\t")
		parts := strings.Fields(meta)
		if !ok || len(parts) != 3 || !fileuri.RetainedRelativePath(path) || !OID(r.ObjectFormat, parts[2]) {
			return nil, errors.New("capturegit: invalid tree entry")
		}
		out = append(out, Entry{path, parts[0], parts[2], parts[1]})
	}
	return out, nil
}
func Blob(ctx context.Context, r Repository, e Entry) ([]byte, error) {
	if !OID(r.ObjectFormat, e.OID) || (e.Mode != "100644" && e.Mode != "100755") || e.Kind != "blob" {
		return nil, errors.New("capturegit: unsupported source mode/type")
	}
	raw, err := runInput(ctx, r.GitDir, strings.NewReader(e.OID+"\n"), "--git-dir="+r.GitDir, "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	return decodeBlobBatch(raw, e.OID)
}

func decodeBlobBatch(raw []byte, oid string) ([]byte, error) {
	header, body, ok := bytes.Cut(raw, []byte{'\n'})
	if ok && string(header) == oid+" missing" && len(body) == 0 {
		return nil, errors.New("capturegit: missing blob object")
	}
	fields := bytes.Split(header, []byte{' '})
	if !ok || len(fields) != 3 || string(fields[0]) != oid {
		return nil, errors.New("capturegit: invalid blob batch header")
	}
	switch string(fields[1]) {
	case "blob", "commit", "tree", "tag":
	default:
		return nil, errors.New("capturegit: invalid blob batch header")
	}
	// Accept decimal digits only, not a sign or whitespace. ParseUint rejects
	// overflow; compare against the received length before any int conversion
	// or allocation. The received buffer, not an arbitrary quota, is the bound.
	for _, c := range fields[2] {
		if c < '0' || c > '9' {
			return nil, errors.New("capturegit: invalid blob batch size")
		}
	}
	size, err := strconv.ParseUint(string(fields[2]), 10, 64)
	if err != nil || len(body) == 0 || size != uint64(len(body)-1) || body[len(body)-1] != '\n' {
		return nil, errors.New("capturegit: invalid blob batch framing")
	}
	// Classify known non-blob objects only after validating the complete frame.
	if string(fields[1]) != "blob" {
		return nil, errors.New("capturegit: expected blob object")
	}
	// Do not retain the frame/header backing allocation as source payload.
	out := make([]byte, len(body)-1)
	copy(out, body[:len(body)-1])
	return out, nil
}
func Resolve(ctx context.Context, r Repository, s Source) ([]byte, error) {
	return resolve(ctx, r, s, false)
}

// commitTypeObserved is private to the operation-owned ReadScope. It records
// historical native type evidence only, not current object immutability or a
// safety verdict. Every new binding still observes its own mapping and bytes.
func resolve(ctx context.Context, r Repository, s Source, commitTypeObserved bool) ([]byte, error) {
	if err := ValidateSource(r, s); err != nil {
		return nil, err
	}
	// Resolve through retained Git metadata; workspace source may have been deleted.
	if err := verifyReadLocator(ctx, r); err != nil {
		return nil, err
	}
	if !commitTypeObserved {
		if err := verifyCommitType(ctx, r); err != nil {
			return nil, err
		}
	}
	entries, err := treeEntriesAt(ctx, r, []string{s.Path})
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Path != s.Path {
			continue
		}
		if e.OID != s.Blob || e.Mode != s.Mode {
			return nil, errors.New("capturegit: commit/path/blob correspondence")
		}
		raw, err := Blob(ctx, r, e)
		if err != nil {
			return nil, err
		}
		if Digest(raw) != s.Digest || uint64(len(raw)) != s.ByteLength {
			return nil, errors.New("capturegit: digest/length mismatch")
		}
		return raw, nil
	}
	return nil, errors.New("capturegit: path absent from pinned commit")
}
