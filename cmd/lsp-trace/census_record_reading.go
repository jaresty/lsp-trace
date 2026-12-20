//go:build darwin || linux

package main

// Reading delivery is an observation over native accounted readers. It has no
// journal, lease, submission, source resolver, or persistent workflow state.
import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	ai "lsp-trace/internal/applicationinventory"
	dr "lsp-trace/internal/describerequest"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

type censusReadingSelection struct{ Section, MemberID string }
type censusReadingRequest struct {
	TaskID                                              string
	Binding                                             ai.RecordBinding
	Members                                             []string
	Sections                                            []censusReadingSelection `json:",omitempty"`
	MaxFileBytes, MaxFileLines, MaxTotalBytes, MaxFiles int                      `json:",omitempty"`
}
type censusReadingReader interface {
	censusViewReader
	Read(context.Context, string, string, string, int, int) (sc.DurableDescribePageV1, error)
}
type censusReadingPart struct {
	File                 string
	Offset, Bytes, Lines int
	SHA256               string
}
type censusReadingSection struct {
	Section, MemberID, ContentPath, Status, SHA256 string
	Bytes                                          int
	Parts                                          []censusReadingPart
}
type censusReadingManifest struct {
	Version                                                    string
	Binding                                                    ai.RecordBinding
	TaskID, Role, Actor                                        string
	Candidate                                                  *ai.DescriptionCandidate `json:",omitempty"`
	Index, Original                                            publication.StoredObject
	BackingReadCalls, BackingDecodedBytes, AdditionalReadCalls int
	Coverage, Accounting                                       string
	Sections                                                   []censusReadingSection
}
type censusReadingReceipt struct {
	Version, Directory, Manifest, SHA256 string
	Bytes                                int
	Binding                              ai.RecordBinding
	TaskID, Role                         string
	Candidate                            *ai.DescriptionCandidate `json:",omitempty"`
}

func censusReadingDigest(raw []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) }

// Validate exact field spelling recursively as well as duplicates, nulls and EOF.
// encoding/json alone accepts aliases and repeated keys.
func censusReadingJSON(raw []byte, target any) error {
	if !utf8.Valid(raw) {
		return ai.ErrDurableInventory
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	var walk func(reflect.Type) error
	walk = func(t reflect.Type) error {
		tok, err := d.Token()
		if err != nil || tok == nil {
			return ai.ErrDurableInventory
		}
		switch t.Kind() {
		case reflect.Struct:
			if tok != json.Delim('{') {
				return ai.ErrDurableInventory
			}
			seen := map[string]bool{}
			for d.More() {
				key, e := d.Token()
				if e != nil {
					return e
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return ai.ErrDurableInventory
				}
				seen[name] = true
				f, ok := t.FieldByName(name)
				if !ok || f.PkgPath != "" {
					return ai.ErrDurableInventory
				}
				if e = walk(f.Type); e != nil {
					return e
				}
			}
			if _, err = d.Token(); err != nil {
				return err
			}
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				if !seen[f.Name] && !strings.Contains(f.Tag.Get("json"), "omitempty") {
					return ai.ErrDurableInventory
				}
			}
		case reflect.Slice:
			if tok != json.Delim('[') {
				return ai.ErrDurableInventory
			}
			for d.More() {
				if err = walk(t.Elem()); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case reflect.String:
			if _, ok := tok.(string); !ok {
				return ai.ErrDurableInventory
			}
		case reflect.Int:
			if _, ok := tok.(float64); !ok {
				return ai.ErrDurableInventory
			}
		default:
			return ai.ErrDurableInventory
		}
		return nil
	}
	if err := walk(reflect.TypeOf(target).Elem()); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return ai.ErrDurableInventory
	}
	return json.Unmarshal(raw, target)
}
func censusParseReading(r io.Reader) (censusReadingRequest, error) {
	// Defaults apply only to absent keys. The strict decoder rejects null and
	// preserves explicit zero/negative/oversized values for validation below.
	q := censusReadingRequest{MaxFileBytes: 32768, MaxFileLines: 1400, MaxTotalBytes: 8 << 20, MaxFiles: 4096}
	if r == nil {
		return q, ai.ErrDurableInventory
	}
	raw, e := io.ReadAll(io.LimitReader(r, 65537))
	if e != nil {
		return q, e
	}
	if len(raw) > 65536 || censusReadingJSON(raw, &q) != nil {
		return q, ai.ErrDurableInventory
	}
	return q, censusValidateReading(q)
}
func censusValidateReading(q censusReadingRequest) error {
	if q.TaskID == "" || q.Members == nil || q.MaxFileBytes < 1 || q.MaxFileBytes > 32768 || q.MaxFileLines < 1 || q.MaxFileLines > 1400 || q.MaxTotalBytes < 1 || q.MaxTotalBytes > 8<<20 || q.MaxFiles < 1 || q.MaxFiles > 4096 {
		return ai.ErrDurableInventory
	}
	seen := map[string]bool{}
	for _, m := range q.Members {
		if m == "" || m == "-" || seen[m] {
			return ai.ErrDurableInventory
		}
		seen[m] = true
	}
	seen = map[string]bool{}
	for _, s := range q.Sections {
		switch s.Section {
		case "relations", "facets", "partition", "all-relations", "members":
		default:
			return ai.ErrDurableInventory
		}
		if censusRecordViewSelection(s.Section, s.MemberID) != nil {
			return ai.ErrDurableInventory
		}
		key := s.Section + "\x00" + s.MemberID
		if seen[key] {
			return ai.ErrDurableInventory
		}
		seen[key] = true
	}
	return nil
}
func censusReadingStable(a, b ai.DurableTask) bool {
	// These native accounting/delivery observations may advance during reads.
	a.Used, b.Used = 0, 0
	a.Work, b.Work = 0, 0
	a.Packets, b.Packets = 0, 0
	a.SemanticReservedNS, b.SemanticReservedNS = 0, 0
	a.RequiredInputNextOffset, b.RequiredInputNextOffset = 0, 0
	return reflect.DeepEqual(a, b)
}
func censusReadingBindingValid(b ai.RecordBinding) bool {
	return b.Version == ai.RecordsVersionV1 && b.Index >= 0 && b.LeadID != "" &&
		(publication.StoredObject{ID: b.RunID, Bytes: 1}).Valid() &&
		strings.HasPrefix(b.SHA256, "sha256:") &&
		(publication.StoredObject{ID: strings.TrimPrefix(b.SHA256, "sha256:"), Bytes: b.Bytes}).Valid()
}

// Shared phase/identity gate for discovery and delivery. Reviewer contracts do
// not carry the Describe-only V4 marker; their exact candidate identifies the
// selected record. Delivery still independently verifies actual Evidence.Schema.
func censusReadingTaskEligible(t ai.DurableTask) bool {
	if t.TaskID == "" || t.Actor == "" || t.Status != "PENDING" {
		return false
	}
	if t.Phase == "Describe" {
		return t.Role == "interpreter" && t.DescriptionCandidate == nil
	}
	c := t.DescriptionCandidate
	return t.Phase == "DescriptionReview" && t.Role == "reviewer" &&
		t.DescriptionReview == ai.DescriptionReviewExactCandidateV1 && c != nil &&
		c.Version == ai.DescriptionReviewExactCandidateV1 && c.ID == c.AuthorTask &&
		(publication.StoredObject{ID: c.ID, Bytes: 1}).Valid() && c.Raw.Valid() && c.Description.Valid() &&
		censusReadingBindingValid(c.Binding) && c.Binding.RunID == t.RunID
}
func censusReadingDiscoveryEligible(t ai.DurableTask) bool {
	return censusReadingTaskEligible(t) && (t.Phase == "DescriptionReview" || t.Contract.RetainedDescribeContract == dr.RetainedDescribeContractV4)
}
func censusReadingEligible(t ai.DurableTask, r ai.RecordWork, b ai.RecordBinding) bool {
	if !censusReadingTaskEligible(t) || !censusReadingBindingValid(b) || t.RunID != b.RunID || r.Binding != b || r.Index != b.Index || r.LeadID != b.LeadID {
		return false
	}
	if t.Phase == "Describe" {
		return r.Status == "PENDING"
	}
	return r.Status == "AWAITING_REVIEW" && t.DescriptionCandidate.Binding == b
}
func censusReadingOverlap(a, b string) bool {
	rel, e := filepath.Rel(a, b)
	return e == nil && (rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}
func censusReadingParent(parent, store, workspace string) (*os.Root, error) {
	if !filepath.IsAbs(parent) || filepath.Clean(parent) != parent {
		return nil, ai.ErrDurableInventory
	}
	canonical, e := filepath.EvalSymlinks(parent)
	if e != nil || canonical != parent {
		return nil, ai.ErrDurableInventory
	}
	if store == "" || !filepath.IsAbs(store) {
		return nil, ai.ErrDurableInventory
	}
	canonical, e = filepath.EvalSymlinks(store)
	if e != nil {
		return nil, e
	}
	if censusReadingOverlap(parent, canonical) || censusReadingOverlap(canonical, parent) {
		return nil, ai.ErrDurableInventory
	}
	if workspace != "" {
		u, e := url.Parse(workspace)
		if e != nil {
			return nil, e
		}
		w := workspace
		if u.Scheme == "file" {
			if u.Host != "" && u.Host != "localhost" {
				return nil, ai.ErrDurableInventory
			}
			w = u.Path
		} else if u.Scheme != "" {
			return nil, ai.ErrDurableInventory
		}
		if filepath.IsAbs(w) {
			if resolved, e := filepath.EvalSymlinks(w); e == nil {
				w = resolved
			}
			if censusReadingOverlap(parent, w) || censusReadingOverlap(w, parent) {
				return nil, ai.ErrDurableInventory
			}
		}
	}
	root, e := os.OpenRoot(parent)
	if e != nil {
		return nil, e
	}
	info, e := root.Stat(".")
	if e != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		root.Close()
		return nil, ai.ErrDurableInventory
	}
	return root, nil
}

// Reuse the exact RecordView native page contract, once for this whole delivery.
func censusReadingBacking(ctx context.Context, s censusViewReader, task string, b ai.RecordBinding, m sc.RetainedWorkspaceRootManifestV3) ([]byte, int, error) {
	var raw []byte
	calls := 0
	for offset := 0; offset < m.SharedContext.Bytes; {
		if e := ctx.Err(); e != nil {
			return nil, calls, e
		}
		p, e := s.RecordRead(ctx, task, b, "shared-context", offset, sc.RetainedWorkspaceChunkBytesV3)
		calls++
		if e != nil {
			return nil, calls, e
		}
		if p.Binding != b || p.TaskID != task || p.Artifact != "shared-context" || p.Offset != offset || p.Next != offset+len(p.Data) || len(p.Data) == 0 || p.Next > m.SharedContext.Bytes || p.Total != m.SharedContext.Bytes || p.Index != m.SharedIndex || p.Original != m.SharedContext {
			return nil, calls, ai.ErrDurableInventory
		}
		raw = append(raw, p.Data...)
		offset = p.Next
	}
	return raw, calls, nil
}
func censusReadingArtifact(ctx context.Context, s censusReadingReader, t ai.DurableTask, name string, n int, digest string) ([]byte, int, error) {
	if n < 1 || n > 8<<20 {
		return nil, 0, ai.ErrDurableInventory
	}
	var raw []byte
	calls := 0
	for len(raw) < n {
		if e := ctx.Err(); e != nil {
			return nil, calls, e
		}
		p, e := s.Read(ctx, t.RunID, t.TaskID, name, len(raw), min(32768, n-len(raw)))
		calls++
		if e != nil {
			return nil, calls, e
		}
		if p.RunID != t.RunID || p.TaskID != t.TaskID || p.ArtifactID != name || p.Offset != len(raw) || p.Total != n || len(p.Data) == 0 || len(p.Data) > n-len(raw) {
			return nil, calls, ai.ErrDurableInventory
		}
		raw = append(raw, p.Data...)
	}
	if censusReadingDigest(raw) != digest {
		return nil, calls, ai.ErrDurableInventory
	}
	return raw, calls, nil
}
func censusReadingRejected(ctx context.Context, s censusReadingReader, t ai.DurableTask, c ai.DescriptionCandidate) ([]byte, int, error) {
	descriptor, err := json.Marshal(c)
	if err != nil {
		return nil, 0, err
	}
	index := publication.StoredObject{ID: strings.TrimPrefix(censusReadingDigest(descriptor), "sha256:"), Bytes: len(descriptor)}
	var raw []byte
	calls := 0
	if c.Raw.Bytes < 1 || c.Raw.Bytes > 8<<20 {
		return nil, 0, ai.ErrDurableInventory
	}
	for len(raw) < c.Raw.Bytes {
		if e := ctx.Err(); e != nil {
			return nil, calls, e
		}
		p, e := s.RecordRead(ctx, t.TaskID, c.Binding, "rejected-candidate", len(raw), min(32768, c.Raw.Bytes-len(raw)))
		calls++
		if e != nil {
			return nil, calls, e
		}
		if p.Binding != c.Binding || p.TaskID != t.TaskID || p.Artifact != "rejected-candidate" || p.Index != index || p.Original != c.Raw || p.Offset != len(raw) || p.Next != len(raw)+len(p.Data) || len(p.Data) == 0 || p.Next > c.Raw.Bytes || p.Total != c.Raw.Bytes {
			return nil, calls, ai.ErrDurableInventory
		}
		raw = append(raw, p.Data...)
	}
	if censusReadingDigest(raw) != "sha256:"+c.Raw.ID {
		return nil, calls, ai.ErrDurableInventory
	}
	return raw, calls, nil
}

// Split only at line boundaries, except an overlong line may be split at a UTF-8
// boundary. Parts concatenate exactly; no separator or final newline is added.
func censusReadingSplit(raw []byte, q censusReadingRequest) ([][]byte, error) {
	if !utf8.Valid(raw) {
		return nil, ai.ErrDurableInventory
	}
	if len(raw) == 0 {
		return [][]byte{{}}, nil
	}
	var parts [][]byte
	for len(raw) > 0 {
		end := min(len(raw), q.MaxFileBytes)
		for end > 0 && end < len(raw) && !utf8.RuneStart(raw[end]) {
			end--
		}
		if end == 0 {
			return nil, ai.ErrDurableInventory
		}
		lines, last := 0, 0
		for i, c := range raw[:end] {
			if c == '\n' {
				lines++
				last = i + 1
				if lines == q.MaxFileLines {
					end = last
					break
				}
			}
		}
		if end < len(raw) && last > 0 {
			end = last
		}
		parts = append(parts, raw[:end])
		raw = raw[end:]
	}
	return parts, nil
}
func censusReadingLines(raw []byte) int {
	n := bytes.Count(raw, []byte{'\n'})
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		n++
	}
	return n
}

func censusRecordReading(ctx context.Context, s censusReadingReader, store, parent, run string, index int, q censusReadingRequest) (receipt censusReadingReceipt, err error) {
	bad := func() (censusReadingReceipt, error) { return censusReadingReceipt{}, ai.ErrDurableInventory }
	if ctx == nil || censusValidateReading(q) != nil || q.Binding.RunID != run || q.Binding.Index != index {
		return bad()
	}
	if e := ctx.Err(); e != nil {
		return receipt, e
	}
	work, e := s.Work(ctx, run)
	if e != nil {
		return receipt, e
	}
	t := work.Task
	if t.TaskID != q.TaskID || index < 0 || index >= len(work.Records) || !censusReadingEligible(t, work.Records[index], q.Binding) {
		return bad()
	}
	packet, e := s.RecordPacket(ctx, q.Binding)
	if e != nil {
		return receipt, e
	}
	var header struct{ Schema string }
	if packet.Binding != q.Binding || len(packet.Evidence) != q.Binding.Bytes || censusReadingDigest(packet.Evidence) != q.Binding.SHA256 || json.Unmarshal(packet.Evidence, &header) != nil || header.Schema != sc.RetainedWorkspaceEvidenceVersionV4 {
		return bad()
	}
	m, e := sc.ParseRetainedWorkspaceReferenceEvidence(packet.Evidence, run, q.Binding.LeadID)
	if e != nil {
		return receipt, e
	}
	pr, e := censusReadingParent(parent, store, m.RootUnit.Workspace)
	if e != nil {
		return receipt, e
	}
	defer pr.Close()
	raw, calls, e := censusReadingBacking(ctx, s, q.TaskID, q.Binding, m)
	if e != nil {
		return receipt, e
	}
	shared, e := censusViewShared(raw, m)
	if e != nil {
		return receipt, e
	}
	manifest := censusReadingManifest{Version: "lsp-trace.census-reading.v1", Binding: q.Binding, TaskID: q.TaskID, Role: t.Role, Actor: t.Actor, Candidate: t.DescriptionCandidate, Index: m.SharedIndex, Original: m.SharedContext, BackingReadCalls: calls, BackingDecodedBytes: len(raw), Coverage: censusViewCoverage + " " + censusDependenciesCoverage + " Only indexed sections were delivered. Unselected members and sections are unread scope; integrity is not comprehension. This handoff is an observation, not a lease.", Accounting: "SPENDING_READ: one complete shared backing pass; additional descriptor/candidate reads are accounted. Failed reads may spend. No replay or deadline renewal."}
	var files [][]byte
	total := 0
	add := func(section, member, path, status string, content []byte) error {
		parts, e := censusReadingSplit(content, q)
		if e != nil {
			return e
		}
		row := censusReadingSection{Section: section, MemberID: member, ContentPath: path, Status: status, SHA256: censusReadingDigest(content), Bytes: len(content)}
		if len(content) == 0 {
			row.Status = "EMPTY"
		}
		off := 0
		for _, part := range parts {
			if len(files)+2 > q.MaxFiles || len(part) > q.MaxTotalBytes-total {
				return ai.ErrDurableInventory
			}
			row.Parts = append(row.Parts, censusReadingPart{File: fmt.Sprintf("part-%06d", len(files)), Offset: off, Bytes: len(part), Lines: censusReadingLines(part), SHA256: censusReadingDigest(part)})
			files = append(files, part)
			off += len(part)
			total += len(part)
		}
		manifest.Sections = append(manifest.Sections, row)
		return nil
	}
	assignment, e := censusAssignRecord(t, work.Records[index], packet)
	if e != nil {
		return receipt, e
	}
	if t.Role == "interpreter" {
		for name, argv := range assignment.Assignment.Operations {
			assignment.Assignment.Operations[name] = censusPinOperation(argv, "--store", store)
		}
		data, e := json.MarshalIndent(assignment.Assignment, "", "  ")
		if e != nil {
			return receipt, e
		}
		if e = add("assignment", "", "original selected record assignment", "COMPLETE", data); e != nil {
			return receipt, e
		}
		if c := assignment.Assignment.RejectedCandidate; c != nil {
			if c.Binding != q.Binding {
				return bad()
			}
			data, n, e := censusReadingRejected(ctx, s, t, *c)
			manifest.AdditionalReadCalls += n
			if e != nil {
				return receipt, e
			}
			if e = add("rejected-candidate", "", "RejectedCandidate.Raw", "COMPLETE", data); e != nil {
				return receipt, e
			}
		}
	} else {
		c := t.DescriptionCandidate
		n := 0
		for _, a := range t.Artifacts {
			if a.ID == "input" {
				if n != 0 {
					return bad()
				}
				n = a.Bytes
			}
		}
		descriptor, count, e := censusReadingArtifact(ctx, s, t, "input", n, t.InputSHA256)
		manifest.AdditionalReadCalls += count
		if e != nil {
			return receipt, e
		}
		var current ai.DescriptionCandidate
		if json.Unmarshal(descriptor, &current) != nil || current != *c {
			return bad()
		}
		candidate, count, e := censusReadingArtifact(ctx, s, t, "candidate", c.Raw.Bytes, "sha256:"+c.Raw.ID)
		manifest.AdditionalReadCalls += count
		if e != nil {
			return receipt, e
		}
		// Only the original reviewer task and narrow retained source-reading metadata.
		reviewer := struct {
			Task                           ai.DurableTask
			RetainedInstructions, Coverage string
		}{censusAdvertiseReading(t), assignment.Assignment.RetainedInstructions, manifest.Coverage}
		for name, argv := range reviewer.Task.Contract.Operations {
			reviewer.Task.Contract.Operations[name] = censusPinOperation(argv, "--store", store)
		}
		instructions, e := json.MarshalIndent(reviewer, "", "  ")
		if e != nil {
			return receipt, e
		}
		for _, v := range []struct {
			name string
			data []byte
		}{{"review-instructions", instructions}, {"candidate-descriptor", descriptor}, {"candidate", candidate}} {
			if e = add(v.name, "", v.name, "COMPLETE", v.data); e != nil {
				return receipt, e
			}
		}
	}
	selections := []censusReadingSelection{{"root", "-"}, {"manifest", "-"}, {"dependencies", "-"}}
	for _, member := range q.Members {
		selections = append(selections, censusReadingSelection{"member", member}, censusReadingSelection{"member-info", member})
	}
	selections = append(selections, q.Sections...)
	for _, sel := range selections {
		var content, path, status, id string
		if sel.Section == "dependencies" {
			content, path, status, id, e = censusViewDependencies(m, shared, q.Binding, q.TaskID, store, "json")
		} else {
			content, path, status, id, e = censusViewContent(m, shared, sel.Section, sel.MemberID)
		}
		if e != nil {
			return receipt, e
		}
		if e = add(sel.Section, id, path, status, []byte(content)); e != nil {
			return receipt, e
		}
	}
	// The completion manifest is itself bounded and counted, not an unbounded stdout index.
	completion, e := json.Marshal(manifest)
	if e != nil {
		return receipt, e
	}
	if len(completion) > q.MaxFileBytes || censusReadingLines(completion) > q.MaxFileLines || len(completion) > q.MaxTotalBytes-total || len(files)+1 > q.MaxFiles {
		return bad()
	}
	check := func() error {
		if e := ctx.Err(); e != nil {
			return e
		}
		current, e := s.Task(ctx, run, q.TaskID)
		if e != nil {
			return e
		}
		if !censusReadingStable(t, current) {
			return ai.ErrDurableInventory
		}
		return ctx.Err()
	}
	if e = check(); e != nil {
		return receipt, e
	}
	var nonce [16]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return receipt, e
	}
	name := fmt.Sprintf("reading-%x", nonce)
	if e = pr.Mkdir(name, 0700); e != nil {
		return receipt, e
	}
	child, e := pr.OpenRoot(name)
	if e != nil {
		_ = pr.Remove(name)
		return receipt, e
	}
	defer child.Close()
	success := false
	defer func() {
		if !success {
			_ = child.Remove("completion.json")
			for i := range files {
				_ = child.Remove(fmt.Sprintf("part-%06d", i))
			}
			_ = pr.Remove(name)
		}
	}()
	write := func(name string, data []byte) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		f, e := child.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(data)
		closeErr := f.Close()
		if e != nil {
			return e
		}
		return closeErr
	}
	for i, data := range files {
		if e = write(fmt.Sprintf("part-%06d", i), data); e != nil {
			return receipt, e
		}
	}
	if e = check(); e != nil {
		return receipt, e
	}
	if e = write("completion.json", completion); e != nil {
		return receipt, e
	}
	// Catch cancellation/native task change during the final metadata write too.
	if e = check(); e != nil {
		return receipt, e
	}
	receipt = censusReadingReceipt{Version: manifest.Version, Directory: filepath.Join(parent, name), Manifest: "completion.json", SHA256: censusReadingDigest(completion), Bytes: len(completion), Binding: q.Binding, TaskID: q.TaskID, Role: t.Role, Candidate: t.DescriptionCandidate}
	encoded, e := json.Marshal(receipt)
	if e != nil || len(encoded)+1 > 32768 {
		return bad()
	}
	success = true
	return receipt, nil
}

const censusReadingUsage = "record-packet requires RUN INDEX --reading-dir PRIVATE_PARENT and a strict ReadingRequest on stdin: TaskID, full Binding, explicit Members, optional Sections. Optional MaxFileBytes/MaxFileLines/MaxTotalBytes/MaxFiles default to 32768/1400/8388608/4096; explicit overrides must be positive and within those caps. It spends native reads and creates private files; no raw fallback, inferred destination, replay or renewal."

// Preflight runs before the CLI opens a store, as well as at the injectable
// dispatch boundary. Missing inputs cannot create a store or spend native reads.
func censusReadingPreflight(ctx context.Context, args []string, input io.Reader) (censusReadingRequest, error) {
	var q censusReadingRequest
	if len(args) != 5 || args[3] != "--reading-dir" || args[4] == "" || !filepath.IsAbs(args[4]) || filepath.Clean(args[4]) != args[4] || input == nil {
		return q, fmt.Errorf("%s: %w", censusReadingUsage, ai.ErrDurableInventory)
	}
	index, err := strconv.Atoi(args[2])
	if err != nil || index < 0 {
		return q, ai.ErrDurableInventory
	}
	raw, err := readCensusDurableInputBound(ctx, input, 65536)
	if err != nil {
		return q, err
	}
	q, err = censusParseReading(bytes.NewReader(raw))
	if err != nil {
		return q, err
	}
	if q.Binding.RunID != args[1] || q.Binding.Index != index {
		return q, ai.ErrDurableInventory
	}
	return q, nil
}
func censusRecordPacketDelivery(ctx context.Context, s censusReadingReader, directory string, args []string, input io.Reader) (any, error) {
	q, err := censusReadingPreflight(ctx, args, input)
	if err != nil {
		return nil, err
	}
	return censusRecordReading(ctx, s, directory, args[4], args[1], q.Binding.Index, q)
}

func censusAdvertiseReading(t ai.DurableTask) ai.DurableTask {
	if t.ReviewerRecovery != nil {
		return censusRecoveryFence(t)
	}
	ops := make(map[string][]string, len(t.Contract.Operations))
	for k, v := range t.Contract.Operations {
		if k != "record_packet" {
			ops[k] = v
		}
	}
	t.Contract.Operations = ops
	if !censusReadingDiscoveryEligible(t) {
		return t
	}
	index := "INDEX_FROM_WORK"
	if t.Phase == "DescriptionReview" {
		index = strconv.Itoa(t.DescriptionCandidate.Binding.Index)
	}
	t.Contract.Operations["record_packet"] = []string{"lsp-trace", "census", "durable", "record-packet", t.RunID, index, "--reading-dir", "PRIVATE_PARENT"}
	if !strings.Contains(t.Contract.Rules, censusReadingUsage) {
		t.Contract.Rules += " " + censusReadingUsage
	}
	return t
}
func censusAdvertiseReadingRecord(t ai.DurableTask, r ai.RecordWork) ai.RecordWork {
	ops := make(map[string][]string, len(r.Operations))
	for k, v := range r.Operations {
		if k != "record_packet" {
			ops[k] = v
		}
	}
	r.Operations = ops
	if censusReadingDiscoveryEligible(t) && censusReadingEligible(t, r, r.Binding) {
		r.Operations["record_packet"] = []string{"lsp-trace", "census", "durable", "record-packet", t.RunID, strconv.Itoa(r.Binding.Index), "--reading-dir", "PRIVATE_PARENT"}
	}
	return r
}

func censusReadingOperation(t ai.DurableTask, r ai.RecordWork, p ai.RecordEvidencePacket) []string {
	var h struct{ Schema string }
	if json.Unmarshal(p.Evidence, &h) != nil || h.Schema != sc.RetainedWorkspaceEvidenceVersionV4 || !censusReadingEligible(t, r, p.Binding) {
		return nil
	}
	return []string{"lsp-trace", "census", "durable", "record-packet", t.RunID, strconv.Itoa(p.Binding.Index), "--reading-dir", "PRIVATE_PARENT"}
}
