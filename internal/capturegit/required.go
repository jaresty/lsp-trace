package capturegit

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Binding is an exact byte identity, not an observation or an authority verdict.
// All nine Repository fields and all five Source fields participate in equality.
type Binding struct {
	Repository Repository
	Source     Source
}

// PreloadRequired resolves a finite, explicit required vector atomically. It does
// not alter Resolve's incremental miss policy. On failure even counters and
// historical commit facts remain unchanged. Existing entries retain first-byte
// semantics; callers must still qualify each observation on every hit.
func (s *ReadScope) PreloadRequired(ctx context.Context, required []Binding) error {
	if s == nil || s.self != s {
		return ErrReadScopeClosed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.check(ctx); err != nil {
		return err
	}
	type pathKey struct {
		Repository Repository
		Path       string
	}
	paths := make(map[pathKey]Source)
	for k := range s.entries {
		p := pathKey{k.Repository, k.Source.Path}
		if prev, ok := paths[p]; ok && prev != k.Source {
			return errors.New("capturegit: conflicting retained path binding")
		}
		paths[p] = k.Source
	}
	seen := make(map[sourceKey]bool)
	var repos []Repository
	groups := make(map[Repository][]Source)
	for _, b := range required {
		if err := ValidateSource(b.Repository, b.Source); err != nil {
			return err
		}
		p := pathKey{b.Repository, b.Source.Path}
		if prev, ok := paths[p]; ok && prev != b.Source {
			return errors.New("capturegit: conflicting required path binding")
		}
		paths[p] = b.Source
		key := sourceKey{b.Repository, b.Source}
		if seen[key] {
			continue
		}
		seen[key] = true
		if _, ok := s.entries[key]; ok {
			continue
		}
		if _, ok := groups[b.Repository]; !ok {
			repos = append(repos, b.Repository)
		}
		groups[b.Repository] = append(groups[b.Repository], b.Source)
	}
	if len(repos) == 0 {
		return s.check(ctx)
	}
	active, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.origin, cancel)
	defer func() { stop(); cancel() }()
	// Private stage borrows only immutable bytes. All maps and counters are local;
	// the outer lock serializes publication with Resolve and Close.
	stage := &ReadScope{origin: active, entries: make(map[sourceKey][]byte), payloads: make(map[payloadKey]struct{}), commitFacts: make(map[Repository]struct{}), stats: s.stats}
	stage.self = stage
	for k, v := range s.entries {
		stage.entries[k] = v
	}
	for k := range s.payloads {
		stage.payloads[k] = struct{}{}
	}
	for k := range s.commitFacts {
		stage.commitFacts[k] = struct{}{}
	}
	for _, r := range repos {
		sources := groups[r]
		if len(sources) == 1 {
			// Preserve the original five-command fresh / four-command historical path.
			if _, err := stage.Resolve(active, r, sources[0]); err != nil {
				return err
			}
			continue
		}
		_, observed := stage.commitFacts[r]
		raw, err := resolveRequired(active, r, sources, observed)
		if err != nil {
			return err
		}
		for i, source := range sources {
			if err := stage.retainRequired(sourceKey{r, source}, raw[i]); err != nil {
				return err
			}
		}
	}
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := active.Err(); err != nil {
		return err
	}
	s.entries, s.payloads, s.commitFacts, s.stats = stage.entries, stage.payloads, stage.commitFacts, stage.stats
	return nil
}

func (s *ReadScope) retainRequired(key sourceKey, raw []byte) error {
	n, err := keyBytes(key)
	if err != nil {
		return err
	}
	next := s.stats
	charges := []struct {
		target *uint64
		amount uint64
	}{
		{&next.Requests, 1}, {&next.Misses, 1}, {&next.Bindings, 1},
		{&next.PayloadBytes, uint64(len(raw))}, {&next.PayloadCapacityBytes, uint64(cap(raw))},
		{&next.KeyBytes, n}, {&next.EntryBytes, logicalBindingEntryBytes},
		{&next.Retained, uint64(cap(raw))}, {&next.Retained, n}, {&next.Retained, logicalBindingEntryBytes},
	}
	payload := payloadKey{key.Source.Digest, key.Source.ByteLength}
	_, seen := s.payloads[payload]
	if !seen {
		charges = append(charges, struct {
			target *uint64
			amount uint64
		}{&next.UniquePayloads, 1}, struct {
			target *uint64
			amount uint64
		}{&next.UniquePayloadBytes, uint64(len(raw))}, struct {
			target *uint64
			amount uint64
		}{&next.EntryBytes, logicalPayloadEntryBytes}, struct {
			target *uint64
			amount uint64
		}{&next.Retained, logicalPayloadEntryBytes})
	}
	_, observed := s.commitFacts[key.Repository]
	if !observed {
		charges = append(charges, struct {
			target *uint64
			amount uint64
		}{&next.EntryBytes, logicalCommitFactEntryBytes}, struct {
			target *uint64
			amount uint64
		}{&next.Retained, logicalCommitFactEntryBytes})
	}
	for _, c := range charges {
		if err := addReadCount(c.target, c.amount); err != nil {
			return err
		}
	}
	owned := cloneKey(key)
	s.entries[owned] = raw
	if !seen {
		s.payloads[payloadKey{owned.Source.Digest, owned.Source.ByteLength}] = struct{}{}
	}
	if !observed {
		s.commitFacts[owned.Repository] = struct{}{}
	}
	if next.Retained > next.PeakRetained {
		next.PeakRetained = next.Retained
	}
	s.stats = next
	return nil
}

func resolveRequired(ctx context.Context, r Repository, sources []Source, observed bool) ([][]byte, error) {
	if !observed {
		if err := verifyReadLocator(ctx, r); err != nil {
			return nil, err
		}
		if err := verifyCommitType(ctx, r); err != nil {
			return nil, err
		}
	}
	if err := selectedMappings(ctx, r, sources); err != nil {
		return nil, err
	}
	if err := verifyReadLocator(ctx, r); err != nil {
		return nil, err
	}
	var input strings.Builder
	for _, s := range sources {
		input.WriteString(s.Blob)
		input.WriteByte('\n')
	}
	var out [][]byte
	err := requiredStream(ctx, r, strings.NewReader(input.String()), func(reader io.Reader) error {
		var err error
		out, err = readRequiredBlobs(reader, sources)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func requiredMappings(raw []byte, r Repository, sources []Source) error {
	if len(sources) == 0 || len(raw) == 0 || raw[len(raw)-1] != 0 {
		return errors.New("capturegit: missing required tree framing")
	}
	wanted := make(map[string]Source, len(sources))
	for _, s := range sources {
		if _, ok := wanted[s.Path]; ok {
			return errors.New("capturegit: duplicate required path")
		}
		wanted[s.Path] = s
	}
	seen := make(map[string]bool, len(sources))
	for _, row := range bytes.Split(raw[:len(raw)-1], []byte{0}) {
		meta, path, ok := strings.Cut(string(row), "\t")
		f := strings.Split(meta, " ")
		s, selected := wanted[path]
		if !ok || len(f) != 3 || !selected || seen[path] || f[0] != s.Mode || f[1] != "blob" || f[2] != s.Blob || !OID(r.ObjectFormat, f[2]) {
			return errors.New("capturegit: required tree mapping mismatch")
		}
		seen[path] = true
	}
	if len(seen) != len(wanted) {
		return errors.New("capturegit: required path missing")
	}
	return nil
}

// Compatibility decoder for the framing guards; native acquisition never buffers
// aggregate stdout. No allocation is sized from a declared frame length.
func decodeRequiredBlobs(raw []byte, sources []Source) ([][]byte, error) {
	return readRequiredBlobs(bytes.NewReader(raw), sources)
}

func readRequiredBlobs(input io.Reader, sources []Source) ([][]byte, error) {
	reader := bufio.NewReader(input)
	out := make([][]byte, len(sources))
	var chunk [32 * 1024]byte
	for i, s := range sources {
		header, err := reader.ReadSlice('\n')
		// Full OID, " blob ", unsigned uint64 decimal, LF. This is a header
		// grammar bound, not a source-size or selected-set quota.
		if err != nil || len(header) > len(s.Blob)+6+20+1 {
			return nil, fmt.Errorf("capturegit: required frame %d header/type/identity", i)
		}
		f := bytes.Split(header[:len(header)-1], []byte{' '})
		if len(f) != 3 || string(f[0]) != s.Blob || string(f[1]) != "blob" || len(f[2]) == 0 {
			return nil, fmt.Errorf("capturegit: required frame %d header/type/identity", i)
		}
		for _, c := range f[2] {
			if c < '0' || c > '9' {
				return nil, errors.New("capturegit: invalid required blob size")
			}
		}
		n, err := strconv.ParseUint(string(f[2]), 10, 64)
		if err != nil || n != s.ByteLength {
			return nil, errors.New("capturegit: required digest/length mismatch")
		}
		h := sha256.New()
		var payload bytes.Buffer
		for remaining := n; remaining > 0; {
			want := uint64(len(chunk))
			if remaining < want {
				want = remaining
			}
			got, err := io.ReadFull(reader, chunk[:int(want)])
			if err != nil {
				return nil, errors.New("capturegit: invalid required blob framing")
			}
			if got > int(^uint(0)>>1)-payload.Len() {
				return nil, errors.New("capturegit: required payload length overflow")
			}
			_, _ = payload.Write(chunk[:got])
			_, _ = h.Write(chunk[:got])
			remaining -= uint64(got)
		}
		lf, err := reader.ReadByte()
		if err != nil || lf != '\n' {
			return nil, errors.New("capturegit: invalid required blob framing")
		}
		if uint64(payload.Len()) != s.ByteLength || "sha256:"+hex.EncodeToString(h.Sum(nil)) != s.Digest {
			return nil, errors.New("capturegit: required digest/length mismatch")
		}
		out[i] = payload.Bytes()
	}
	if _, err := reader.ReadByte(); err != io.EOF {
		return nil, errors.New("capturegit: trailing required blob bytes")
	}
	return out, nil
}

// requiredStream owns one finite child. os/exec copies the finite stdin reader
// concurrently while decode consumes stdout; early decode failure cancels the
// child before Wait joins the writer. Stderr is drained but never retained.
// runInput and the ordinary Resolve error/diagnostic contracts remain untouched.
func requiredStream(ctx context.Context, r Repository, input io.Reader, decode func(io.Reader) error) error {
	if ctx == nil {
		return errors.New("capturegit: context required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	command, err := exec.LookPath("git")
	if err != nil {
		return fmt.Errorf("capturegit: git unavailable: %w", err)
	}
	active, cancel := context.WithCancel(ctx)
	defer cancel()
	args := []string{"--no-optional-locks", "--no-replace-objects", "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "-c", "core.hooksPath=" + os.DevNull, "-c", "gc.auto=0", "-c", "maintenance.auto=false", "-c", "protocol.allow=never", "-c", "core.pager=cat", "-C", r.GitDir, "--git-dir=" + r.GitDir, "cat-file", "--batch"}
	cmd := exec.CommandContext(active, command, args...)
	cmd.Env = Environment()
	cmd.Stdin = input
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		_ = stdout.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("capturegit: --git-dir=%s failed: %w", r.GitDir, err)
	}
	decodeErr := decode(stdout)
	if decodeErr != nil {
		cancel()
		_ = stdout.Close()
	}
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Preserve a native nonzero exit (or input-copy failure) when observed.
	// A process killed by our early-decoder cancellation has no exit code;
	// report the framing cause instead. This uses portable os.ProcessState,
	// never an OS-specific errno or argument-capacity classification.
	if waitErr != nil && (decodeErr == nil || cmd.ProcessState.ExitCode() >= 0) {
		return fmt.Errorf("capturegit: --git-dir=%s failed: %w", r.GitDir, waitErr)
	}
	if decodeErr != nil {
		return decodeErr
	}
	return nil
}

// selectedMappings reads only immediate directory-entry metadata on selected
// paths. One invocation carries one full object ID (the verified commit for the
// root, then tree OIDs), never a path vector. A directory is reused only within
// this invocation's tree phase, and every native call has fresh safety checks.
// Whole directory metadata can be large; it is not a constant-memory promise.
func selectedMappings(ctx context.Context, r Repository, sources []Source) error {
	type selection struct {
		children map[string]*selection
		source   *Source
	}
	root := &selection{children: make(map[string]*selection)}
	for i := range sources {
		node := root
		for _, part := range strings.Split(sources[i].Path, "/") {
			if part == "" || part == "." || part == ".." || strings.ContainsRune(part, 0) || node.source != nil {
				return errors.New("capturegit: invalid required path prefix")
			}
			if node.children[part] == nil {
				node.children[part] = &selection{children: make(map[string]*selection)}
			}
			node = node.children[part]
		}
		if node.source != nil || len(node.children) != 0 {
			return errors.New("capturegit: duplicate or prefix required path")
		}
		node.source = &sources[i]
	}
	type pending struct {
		oid  string
		node *selection
	}
	queue := []pending{{r.Commit, root}}
	for len(queue) != 0 {
		current := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if current.node != root {
			// ls-tree accepts and peels commits/tags. Parent entry metadata
			// alone does not establish the child's actual object type.
			if err := verifyReadLocator(ctx, r); err != nil {
				return err
			}
			typeRaw, err := readRepository(ctx, r, "cat-file", "-t", current.oid)
			if err != nil {
				return err
			}
			if string(typeRaw) != "tree\n" {
				return errors.New("capturegit: required child object is not a tree")
			}
		}
		// Recheck after type inspection; retain ls-tree's native object
		// integrity verification. These phases are not an atomic Git snapshot.
		if err := verifyReadLocator(ctx, r); err != nil {
			return err
		}
		raw, err := readRepository(ctx, r, "ls-tree", "-z", current.oid)
		if err != nil {
			return err
		}
		entries, err := requiredDirectory(raw, r.ObjectFormat)
		if err != nil {
			return err
		}
		for name, node := range current.node.children {
			e, ok := entries[name]
			if !ok {
				return errors.New("capturegit: required path missing")
			}
			if node.source != nil {
				s := node.source
				if e.Kind != "blob" || e.Mode != s.Mode || e.OID != s.Blob {
					return errors.New("capturegit: required tree mapping mismatch")
				}
			} else {
				if e.Kind != "tree" || e.Mode != "040000" {
					return errors.New("capturegit: required path prefix is not a tree")
				}
				queue = append(queue, pending{e.OID, node})
			}
		}
	}
	return nil
}

func requiredDirectory(raw []byte, format string) (map[string]Entry, error) {
	entries := make(map[string]Entry)
	if len(raw) == 0 {
		return entries, nil
	}
	if raw[len(raw)-1] != 0 {
		return nil, errors.New("capturegit: missing required tree framing")
	}
	for _, row := range bytes.Split(raw[:len(raw)-1], []byte{0}) {
		meta, name, ok := strings.Cut(string(row), "\t")
		f := strings.Split(meta, " ")
		if !ok || len(f) != 3 || name == "" || name == "." || name == ".." || strings.Contains(name, "/") || !OID(format, f[2]) {
			return nil, errors.New("capturegit: invalid required tree entry")
		}
		kind := ""
		switch f[0] {
		case "040000":
			kind = "tree"
		case "100644", "100755", "120000":
			kind = "blob"
		case "160000":
			kind = "commit"
		}
		if kind == "" || f[1] != kind {
			return nil, errors.New("capturegit: inconsistent required tree entry")
		}
		if _, duplicate := entries[name]; duplicate {
			return nil, errors.New("capturegit: duplicate required tree entry")
		}
		entries[name] = Entry{name, f[0], f[2], f[1]}
	}
	return entries, nil
}
