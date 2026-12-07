//go:build darwin || linux

package inventorysuccessor

import (
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/censussourceplan"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/scopejob"
	"lsp-trace/sessionruntime"
	"net/url"
	"path/filepath"
	"sort"
)

const nativeFan = 16
const nativeRows = 128
const nativePrefix = "folder-native-run-"

var errNativeBudget = errors.New("native sorted run prepayment exhausted")

type nativeRow struct {
	Path     string `json:"p"`
	Language string `json:"l,omitempty"`
	Selected bool   `json:"s,omitempty"`
	Size     int64  `json:"z,omitempty"`
}
type nativePage struct {
	Run  string
	Prev publication.StoredObject `json:",omitzero"`
	Rows []nativeRow
}
type nativeRun struct {
	root  publication.StoredObject
	count uint64
}
type nativeSorter struct {
	ctx                          context.Context
	r                            *publication.Root
	run                          string
	funded, spent, written, read uint64
	levels                       [16][]nativeRun
}

func (s *nativeSorter) pay(n uint64) error {
	if e := s.ctx.Err(); e != nil {
		return e
	}
	if s.spent > s.funded || n > s.funded-s.spent {
		return errNativeBudget
	}
	s.spent += n
	return nil
}
func (s *nativeSorter) write(prev publication.StoredObject, rows []nativeRow) (publication.StoredObject, error) {
	var zero publication.StoredObject
	if len(rows) == 0 || len(rows) > nativeRows {
		return zero, ErrDiscoveryProvenance
	}
	b, e := json.Marshal(nativePage{s.run, prev, rows})
	if e != nil || len(b) > 256<<10 {
		return zero, ErrDiscoveryProvenance
	}
	if e = s.pay(8*uint64(len(b)+1) + 1024); e != nil {
		return zero, e
	}
	ref, e := publication.StoreObject(s.r, nativePrefix, b)
	if e == nil {
		s.written += uint64(len(b))
	}
	return ref, e
}

type nativeReader struct {
	s    *nativeSorter
	ref  publication.StoredObject
	rows []nativeRow
	left uint64
	last string
	asc  bool
}

func (q *nativeReader) next() (nativeRow, bool, error) {
	var zero nativeRow
	if len(q.rows) == 0 {
		if q.left == 0 {
			if q.ref != (publication.StoredObject{}) {
				return zero, false, ErrDiscoveryProvenance
			}
			return zero, false, nil
		}
		if !q.ref.Valid() || q.ref.Bytes > 256<<10 {
			return zero, false, ErrDiscoveryProvenance
		}
		if e := q.s.pay(2*uint64(q.ref.Bytes+1) + 512); e != nil {
			return zero, false, e
		}
		b, e := publication.ReadObject(q.s.r, nativePrefix, q.ref)
		if e != nil {
			return zero, false, e
		}
		q.s.read += uint64(len(b))
		var p nativePage
		if json.Unmarshal(b, &p) != nil || p.Run != q.s.run || len(p.Rows) == 0 || len(p.Rows) > nativeRows || uint64(len(p.Rows)) > q.left {
			return zero, false, ErrDiscoveryProvenance
		}
		q.ref = p.Prev
		q.rows = p.Rows
	}
	i := len(q.rows) - 1
	v := q.rows[i]
	q.rows = q.rows[:i]
	if v.Path == "" || q.last != "" && (q.asc && v.Path <= q.last || !q.asc && v.Path >= q.last) {
		return zero, false, ErrDiscoveryProvenance
	}
	q.last = v.Path
	q.left--
	return v, true, nil
}

// Each merge reverses on-disk traversal direction by prepending immutable
// pages. Every input at a level has the same direction, including unary lifts.
func (s *nativeSorter) merge(runs []nativeRun, asc bool) (nativeRun, error) {
	var out nativeRun
	if len(runs) > nativeFan {
		return out, ErrDiscoveryProvenance
	}
	var rd [nativeFan]nativeReader
	var heads [nativeFan]nativeRow
	var live [nativeFan]bool
	var err error
	for i, r := range runs {
		rd[i] = nativeReader{s: s, ref: r.root, left: r.count, asc: asc}
		heads[i], live[i], err = rd[i].next()
		if err != nil {
			return out, err
		}
	}
	rows := make([]nativeRow, 0, nativeRows)
	last := ""
	for {
		best := -1
		for i := range runs {
			if live[i] && (best < 0 || (asc && heads[i].Path < heads[best].Path) || (!asc && heads[i].Path > heads[best].Path)) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		v := heads[best]
		if last == v.Path {
			return nativeRun{}, censussourceplan.ErrDuplicateIdentity
		}
		last = v.Path
		rows = append(rows, v)
		out.count++
		if len(rows) == nativeRows {
			out.root, err = s.write(out.root, rows)
			if err != nil {
				return nativeRun{}, err
			}
			rows = rows[:0]
		}
		heads[best], live[best], err = rd[best].next()
		if err != nil {
			return nativeRun{}, err
		}
	}
	if len(rows) > 0 {
		out.root, err = s.write(out.root, rows)
	}
	return out, err
}
func (s *nativeSorter) push(level int, r nativeRun) error {
	if level >= len(s.levels) {
		return ErrDiscoveryProvenance
	}
	s.levels[level] = append(s.levels[level], r)
	if len(s.levels[level]) < nativeFan {
		return nil
	}
	v, e := s.merge(s.levels[level], level%2 == 0)
	if e != nil {
		return e
	}
	s.levels[level] = nil
	return s.push(level+1, v)
}
func (s *nativeSorter) add(records []scopejob.Record) error {
	if len(records) > nativeRows {
		return ErrDiscoveryProvenance
	}
	rows := make([]nativeRow, 0, len(records))
	for _, r := range records {
		if r.Kind == "DIRECTORY" {
			continue
		}
		if r.Kind != "REGULAR_FILE" || r.Size < 0 || (r.Role != "SUPPORTED_UNACQUIRED" && r.Role != "NOT_SOURCE") {
			return ErrDiscoveryProvenance
		}
		if e := s.pay(16 * uint64(64+len(r.Path)+len(r.LanguageID))); e != nil {
			return e
		}
		rows = append(rows, nativeRow{r.Path, r.LanguageID, r.Role == "SUPPORTED_UNACQUIRED", r.Size})
	}
	if len(rows) == 0 {
		return nil
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Path > rows[j].Path })
	for i := 1; i < len(rows); i++ {
		if rows[i-1].Path == rows[i].Path {
			return censussourceplan.ErrDuplicateIdentity
		}
	}
	ref, e := s.write(publication.StoredObject{}, rows)
	if e != nil {
		return e
	}
	return s.push(0, nativeRun{ref, uint64(len(rows))})
}
func (s *nativeSorter) seal() (nativeRun, error) {
	var carry nativeRun
	for i := range s.levels {
		group := s.levels[i]
		if carry.count > 0 {
			group = append(group, carry)
		}
		if len(group) == 0 {
			continue
		}
		more := false
		for j := i + 1; j < len(s.levels); j++ {
			more = more || len(s.levels[j]) != 0
		}
		if !more && len(group) == 1 && i%2 == 0 {
			return group[0], nil
		}
		v, e := s.merge(group, i%2 == 0)
		if e != nil {
			return nativeRun{}, e
		}
		carry = v
		if !more && i%2 == 1 {
			return carry, nil
		}
	}
	return nativeRun{}, ErrDiscoveryProvenance
}

// Peaks are consecutive binary subtrees in source order, largest first.
// First/End are priced ordinal bounds; End==0 means no plan members.
type PrepPeak struct {
	Ref               publication.StoredObject
	Pages, First, End uint64
}
type NativePrepCursor struct {
	Peaks                                         []PrepPeak `json:",omitempty"`
	Ranges, RangeBytes, RangeMembers              uint64     `json:",omitempty"`
	Next, Tail                                    publication.StoredObject
	Rows, Members, SourceSpend, Pages, InputBytes uint64
	Last                                          string
}

type StagedNativePlan struct {
	PrepPageBound                                                                                                   int `json:",omitempty"`
	Root                                                                                                            publication.StoredObject
	Identity                                                                                                        string
	Regular, Members, Ranges, StageDebit, WrittenBytes, ReadBytes, SourceDebit, ScanDebit, ScanBytes, StageReserved uint64
}

func (s *nativeSorter) finish(c scopejob.Config) (StagedNativePlan, error) {
	var z StagedNativePlan
	run, e := s.seal()
	if e != nil {
		return z, e
	}
	before, readBefore := s.spent, s.read
	z, e = s.walk(c, run, nil)
	if e != nil {
		return StagedNativePlan{}, e
	}
	z.ScanBytes = s.read - readBefore
	z.ScanDebit = s.spent - before
	if e := s.pay(z.ScanDebit); e != nil {
		return StagedNativePlan{}, e
	}
	z.StageReserved = s.funded
	z.StageDebit = s.spent
	z.WrittenBytes = s.written
	z.ReadBytes = s.read
	return z, nil
}
func (s *nativeSorter) walk(c scopejob.Config, run nativeRun, visit func(int, censusacquisition.SourceFile, uint32, bool) error) (StagedNativePlan, error) {
	var z StagedNativePlan
	var source uint64

	id, e := censussourceplan.NewOrderedIdentity(c.Workspace, 16)
	if e != nil {
		return z, e
	}
	sel, e := censusacquisition.PrepareSourceSelection(c.Workspace, censusacquisition.Filters{Includes: c.Includes, Excludes: c.Excludes})
	if e != nil {
		return z, e
	}
	budget := NewInventoryNativeProfileV1().Limits.SourceBytes
	var used, members, ranges uint64
	in := 0
	q := nativeReader{s: s, ref: run.root, left: run.count, asc: true}
	for {
		v, ok, e := q.next()
		if e != nil {
			return z, e
		}
		if !ok {
			break
		}
		uri := (&url.URL{Scheme: "file", Path: filepath.Join(c.Workspace, v.Path)}).String()
		f := censusacquisition.SourceFile{Path: v.Path, URI: uri, LanguageID: v.Language}
		// Selection, canonical identity encoding and per-member projection use
		// expanded paths. Charge them on both the plan and the freeze scan.
		if e = s.pay(8 * uint64(64+len(f.URI)+len(f.Path)+len(f.LanguageID))); e != nil {
			return z, e
		}
		if v.Selected && v.Language != "go" {
			return z, ErrDiscoveryProvenance
		}
		selected, e := sel.Select(f)
		if e != nil {
			return z, e
		}
		if !selected {
			continue
		}
		if e = id.Append(f); e != nil {
			return z, e
		}
		n := uint64(max(1, min(v.Size, sessionruntime.MaxDocumentSupplyBytes))) + 1
		cap := uint32(n - 1)
		source += 4 * n
		if v.Selected {
			n *= 2
		}
		if n > budget {
			return z, ErrDiscoveryProvenance
		}
		if in == 0 || in == 16 || n > budget-used {
			ranges++
			in = 0
			used = 0
		}
		if visit != nil {
			if e := visit(int(ranges-1), f, cap, v.Selected); e != nil {
				return z, e
			}
		}
		in++
		members++
		used += n
	}
	identity, e := id.Finish()
	if e != nil {
		return z, e
	}
	bound := 0
	// Reuse the encoded identity width already paid by Append, including JSON escaping.
	if ranges > 512 {
		bound = min(256<<10, (12<<10)+nativeRows*(256+id.MaxEncodedFileBytes()))
	}
	return StagedNativePlan{PrepPageBound: bound, Root: run.root, Identity: identity, Regular: run.count, Members: members, Ranges: ranges, SourceDebit: source}, s.ctx.Err()
}
