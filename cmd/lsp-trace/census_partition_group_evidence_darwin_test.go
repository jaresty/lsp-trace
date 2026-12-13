//go:build darwin && lsp_trace_controlled_describe_fixture

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/publication"
	"lsp-trace/sessionruntime"
)

// Decode independently of the production codec; callers separately check the
// receipt binds the manifest and compare every row against the source fixture.
func readDenseObservation(t *testing.T, dir string, manifest []byte) []byte {
	t.Helper()
	var m struct {
		Schema string
		Bytes  int
		SHA256 [32]byte
		Pages  []struct {
			Index, Bytes int
			ID           string
		}
	}
	if json.Unmarshal(manifest, &m) != nil || m.Schema != "lsp-trace.partition-observation-pages.v1" || len(m.Pages) < 2 {
		t.Fatal("missing dense page manifest")
	}
	var out []byte
	for i, r := range m.Pages {
		if r.Index != i || len(r.ID) != 64 || filepath.Base(r.ID) != r.ID || r.Bytes <= 0 || r.Bytes > 65536 {
			t.Fatal("invalid page", i)
		}
		b, e := os.ReadFile(filepath.Join(dir, "observation-page-"+r.ID))
		if e != nil || len(b) != r.Bytes || fmt.Sprintf("%x", sha256.Sum256(b)) != r.ID {
			t.Fatal("dense page verification", i, e)
		}
		out = append(out, b...)
	}
	if len(out) != m.Bytes || sha256.Sum256(out) != m.SHA256 {
		t.Fatal("dense observation mismatch")
	}
	t.Logf("stored observation: pages=%d payload=%d manifest=%d aggregate=%d", len(m.Pages), len(out), len(manifest), len(out)+len(manifest))
	return out
}

// The two-range fixture has a frozen manifest, not a prepared peer head. Adapt
// only its immutable membership into the reader's index format in a scratch root.
func verifySavedDenseRow(t *testing.T, store, run string, payload, manifest []byte) {
	t.Helper()
	get := func(pattern string, v any) {
		p, e := filepath.Glob(filepath.Join(store, pattern+"-*.json"))
		if e != nil || len(p) != 1 {
			t.Fatal(pattern, p, e)
		}
		b, e := os.ReadFile(p[0])
		if e != nil || filepath.Base(p[0]) != fmt.Sprintf("%s-%x.json", pattern, sha256.Sum256(b)) || json.Unmarshal(b, v) != nil {
			t.Fatal("invalid saved", pattern)
		}
	}
	var frozen struct{ Snapshot is.FrozenRangeSnapshot }
	get("folder-frozen", &frozen)
	s := frozen.Snapshot
	var row is.CapturedRangePrefix
	get("folder-prefix", &row)
	if s.Run != run || len(s.Plan.Partitions) != 2 || row.Ordinal != 0 {
		t.Fatal("wrong fixture")
	}
	members := []is.PreparedMember{}
	for _, f := range s.Plan.Partitions[0].Members {
		members = append(members, is.PreparedMember{File: f, Size: s.Sizes[f.URI], Digest: s.Digests[f.URI], Eligible: s.Eligible[f.URI]})
	}
	dir := t.TempDir()
	if e := os.Chmod(dir, 0700); e != nil {
		t.Fatal(e)
	}
	name := "partition-" + run + "-000000"
	if e := os.Mkdir(filepath.Join(dir, name), 0700); e != nil {
		t.Fatal(e)
	}
	const page = 64 << 10
	copyPart := func(file string, n int) []byte {
		t.Helper()
		if n < 1 || n > page || filepath.Base(file) != file {
			t.Fatal("invalid part", file, n)
		}
		f, err := os.Open(filepath.Join(store, name, file))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(n+1)))
		closeErr := f.Close()
		if err != nil || closeErr != nil || len(data) != n {
			t.Fatal("part length", file, err, closeErr)
		}
		if err := os.WriteFile(filepath.Join(dir, name, file), data, 0600); err != nil {
			t.Fatal(err)
		}
		return data
	}
	if row.Observation != fmt.Sprintf("sha256:%x", sha256.Sum256(manifest)) || !bytes.Equal(copyPart("observation.json", len(manifest)), manifest) {
		t.Fatal("unbound scratch observation")
	}
	var meta struct {
		Pages []struct {
			Index, Bytes int
			ID           string
		}
		SHA256 [32]byte
		Bytes  int
	}
	if json.Unmarshal(manifest, &meta) != nil || meta.Bytes != len(payload) || meta.SHA256 != sha256.Sum256(payload) {
		t.Fatal("invalid observation descriptor")
	}
	for i, p := range meta.Pages {
		if p.Index != i || len(p.ID) != 64 || fmt.Sprintf("%x", sha256.Sum256(copyPart("observation-page-"+p.ID, p.Bytes))) != p.ID {
			t.Fatal("unbound scratch page", i)
		}
	}
	size := len(payload)
	quotes := []uint64{uint64(3*size + 2*len(manifest) + len(meta.Pages) + 1 - 2*page)}
	var descriptor struct {
		Documents *sessionruntime.FrozenDocumentManifest
	}
	if json.Unmarshal(payload, &descriptor) != nil || descriptor.Documents == nil {
		t.Fatal("missing document descriptor")
	}
	doc := descriptor.Documents
	raw := copyPart("census-document-manifest", doc.Bytes)
	if sha256.Sum256(raw) != doc.SHA256 || len(raw)%36 != 0 {
		t.Fatal("document manifest binding")
	}
	quotes = append(quotes, uint64(8*len(raw)+1))
	for len(raw) > 0 {
		key := [32]byte(raw[:32])
		n := int(binary.BigEndian.Uint32(raw[32:36]))
		raw = raw[36:]
		data := copyPart(fmt.Sprintf("census-reference-%x", key), n)
		var ref struct {
			Original [32]byte
			Size     int
		}
		if sha256.Sum256(data) != key || json.Unmarshal(data, &ref) != nil || ref.Size < 1 || ref.Size > 8<<20 {
			t.Fatal("document reference binding")
		}
		quotes = append(quotes, uint64(8*n+1), uint64(8*ref.Size+(ref.Size+page-1)/page))
		h := sha256.New()
		for off := 0; off < ref.Size; off += page {
			h.Write(copyPart(fmt.Sprintf("census-original-%x-%04d", ref.Original, off/page), min(page, ref.Size-off)))
		}
		if !bytes.Equal(h.Sum(nil), ref.Original[:]) {
			t.Fatal("original digest")
		}
	}
	var work uint64
	for _, q := range quotes[1:] {
		work += q
	}
	if work != doc.ReadWork {
		t.Fatal("document read work", work, doc.ReadWork)
	}
	r, e := publication.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	b, _ := json.Marshal(map[string]any{"Run": run, "Plan": s.Plan.Identity, "Members": members})
	ref, e := publication.StoreObject(r, "folder-prepared-page-", b)
	if e != nil {
		t.Fatal(e)
	}
	q := uint64(2*(len(b)+1) + 512)
	var idx is.PreparedIndex
	idx.Stage = "PREPARED"
	idx.Plan.Identity = s.Plan.Identity
	idx.Plan.PrepPageBound = len(b)
	idx.Plan.Ranges = 2
	idx.Cursor.Ranges = 2
	idx.Cursor.RangePricing = true
	idx.Cursor.Pages = 1
	idx.Cursor.Peaks = []is.PrepPeak{{Pages: 1, End: 1, Ref: ref, Low: q, High: q, Max: q}}
	const control = 14 * (16 << 10)
	var total, source uint64
	var eligible uint16
	for _, n := range quotes {
		if n == 0 || n > 4<<20 {
			t.Fatal("unbounded quote", n)
		}
		total += n + control
	}
	for i, m := range members {
		source += 4 * (1 + uint64(m.Size))
		if m.Eligible {
			eligible |= 1 << i
		}
	}
	short := errors.New("fixture one-short refusal")
	for _, delta := range []uint64{0, 1} {
		balance := total - delta
		i := 0
		w, src, count, first, last, err := is.VerifyPreparedAuditRow(context.Background(), r, run, s.Den, idx, row, publication.StoredObject{}, [32]byte{}, "", func(n uint64) error {
			if i >= len(quotes) || n != quotes[i] {
				t.Fatalf("unexpected read %d: %d", i, n)
			}
			i++
			charge, ok := is.PreparedPageCharge(n)
			if !ok || charge != n+control {
				t.Fatal("charge mismatch", n, charge)
			}
			if balance < charge {
				return short
			}
			balance -= charge
			return nil
		})
		if i != len(quotes) {
			t.Fatal("incomplete reads", i, len(quotes), err)
		}
		if delta == 1 {
			if !errors.Is(err, short) || balance != quotes[i-1]+control-1 || !reflect.DeepEqual(w, is.FinalRangeWitness{}) || src != 0 || count != 0 || first != "" || last != "" {
				t.Fatal("wrong refusal", err, balance, w)
			}
			continue
		}
		if err != nil || balance != 0 || src != source || count != len(members) || first != members[0].File.Path || last != members[count-1].File.Path || w.Run != run || w.Ordinal != 0 || w.Eligible != eligible || !w.Page.Valid() || w.Observation != row.Observation || w.Completion != row.Completion || !reflect.DeepEqual(w.Captured, row.Captured) || w.ObservationBytes != uint64(size+len(manifest)) {
			t.Fatal("saved p0 audit", err, balance, w)
		}
	}
	t.Logf("fixture exact/one-short: calls=%d charge=%d document-work=%d", len(quotes), total, work)
}

// Validate artifact bindings independently of the command's status projection.
func checkPartitionGroupEvidence(t *testing.T, store, run, logDir string, receipt, observation []byte) {
	t.Helper()
	hash := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	read := func(p string) []byte {
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	object := func(prefix string, ref publication.StoredObject) []byte {
		if !ref.Valid() {
			t.Fatal("invalid object", ref)
		}
		b := read(filepath.Join(store, "durable", prefix+ref.ID+".json"))
		if len(b) != ref.Bytes || hash(b) != ref.ID {
			t.Fatal("bad object", ref)
		}
		return b
	}
	type usage struct {
		Mode, Grant        string
		Requests, Messages uint64
	}
	var rec struct {
		Traversal   usage
		Observation string
		Receipt     publication.StoredObject
	}
	if json.Unmarshal(receipt, &rec) != nil || rec.Observation != "sha256:"+hash(observation) {
		t.Fatal("unbound observation")
	}
	var manifest struct {
		Traversal        usage
		Run, Observation string
		Slots            []struct {
			Lead, Unavailable string
			Source            publication.StoredObject
		}
	}
	names := []string{"LocalRun", "B17"}
	if hundredConfirmedFixture() {
		names = names[:1]
		for n := 2; n <= 100; n++ {
			names = append(names, fmt.Sprintf("B%02d", n))
		}
	}
	if json.Unmarshal(object("folder-range-receipt-", rec.Receipt), &manifest) != nil || manifest.Run != run || manifest.Observation != rec.Observation || len(manifest.Slots) != len(names) {
		t.Fatal("bad partition receipt manifest", manifest)
	}
	ids := map[string]bool{}
	for i, s := range manifest.Slots {
		var original struct {
			Run, Lead, RequestID string
			Trace                json.RawMessage
			Unit                 struct{ ID, Body string }
		}
		body := "func " + names[i] + "() {}"
		if i == 0 {
			body = "func LocalRun() int { return 1234567 }"
		} else if names[i] == "B100" {
			// The existing fixture supplies end character 13 even for B100.
			// Bind the actual selected body; widening the range changes evidence.
			body = "func B100() {"
		}
		if json.Unmarshal(object("inventory-preparation-source-", s.Source), &original) != nil || s.Unavailable != "" || original.Run != run || original.Lead != s.Lead || original.RequestID == "" || ids[original.RequestID] || original.Unit.ID != "sha256:"+hash(original.Trace) || original.Unit.Body != body {
			t.Fatal("unbound original", i, s, original.Unit)
		}
		// The fixture's definitions point outside the admitted range. The
		// existing mixed trace records that gap rather than inventing incoming calls.
		var tr struct {
			DownDepth, UpDepth             int
			IncomingStatus, OutgoingStatus string
			DefinitionGaps                 []struct{ Reason string }
			Outgoing                       []struct {
				Methods []struct{ Method, Status string }
			}
		}
		if json.Unmarshal(original.Trace, &tr) != nil || tr.UpDepth != 2 || tr.DownDepth != 2 || tr.IncomingStatus != "NOT_APPLICABLE" || tr.OutgoingStatus != "SUCCESS_NONEMPTY" || len(tr.DefinitionGaps) != 2 || len(tr.Outgoing) != 1 {
			t.Fatal("original hierarchy disposition", tr)
		}
		for _, gap := range tr.DefinitionGaps {
			if gap.Reason != "TARGET_URI_NOT_ADMITTED" {
				t.Fatal(gap)
			}
		}
		methods := tr.Outgoing[0].Methods
		if len(methods) != 2 || methods[0].Method != "textDocument/definition" || methods[0].Status != "SUCCESS_NONEMPTY" || methods[1].Method != "callHierarchy/outgoingCalls" || methods[1].Status != "SUCCESS_EMPTY" {
			t.Fatal(methods)
		}
		ids[original.RequestID] = true
	}
	grants := 0
	var grantID string
	var tranche struct {
		Requests uint64 `json:"provider_requests"`
		Messages uint64 `json:"provider_messages"`
	}
	err := filepath.WalkDir(filepath.Join(store, "partition-"+run+"-000000"), func(p string, d fs.DirEntry, e error) error {
		if e != nil || d.IsDir() {
			return e
		}
		b := read(p)
		var g struct {
			Schema        string
			RuntimeShares json.RawMessage
			Authorization []byte
			Binding       struct {
				Traversal struct {
					Mode, Claim, Frozen string
					Partition           uint64
				}
				Deadline time.Time
				Limits   sessionruntime.PrivateDiscoveryLimits
			}
			Tranche json.RawMessage
		}
		if json.Unmarshal(b, &g) != nil || g.Schema != "lsp-trace.partition-traversal-grant.v1" {
			return nil
		}
		heads := bytes.Fields(read(logDir + ".heads"))
		if len(heads) < 2 || g.Binding.Traversal.Mode != is.PartitionTraversalPolicy || g.Binding.Traversal.Claim != "sha256:"+string(heads[1]) || len(g.Binding.Traversal.Frozen) != 71 || g.Binding.Traversal.Partition != 0 {
			t.Fatal("invalid frozen traversal binding", g.Binding.Traversal)
		}
		grants++
		grantID = "sha256:" + hash(b)
		var a struct {
			Windows uint64          `json:"max_windows"`
			Expires int64           `json:"expires_unix_nano"`
			Ceiling json.RawMessage `json:"currency_ceiling"`
		}
		if json.Unmarshal(g.Tranche, &tranche) != nil || tranche.Requests != 0 || tranche.Messages != 0 || json.Unmarshal(g.Authorization, &a) != nil || a.Windows != 1 || a.Expires <= 0 || a.Expires != g.Binding.Deadline.UnixNano() || len(g.RuntimeShares) != 0 || g.Binding.Limits != is.NewInventoryNativeProfileV1().Limits || !bytes.Equal(a.Ceiling, g.Tranche) {
			t.Fatal("invalid partition window or split tranche")
		}
		return nil
	})
	if err != nil || grants != 1 {
		t.Fatalf("original grants=%d err=%v", grants, err)
	}
	entries, e := os.ReadDir(logDir)
	if e != nil || len(entries) != 1 {
		t.Fatal("peer journals", entries, e)
	}
	var requests []peerRequest
	if json.Unmarshal(read(filepath.Join(logDir, entries[0].Name())), &requests) != nil {
		t.Fatal("invalid provider journal")
	}
	counts := map[string]int{}
	directions := map[string]map[string]bool{}
	for _, q := range requests {
		counts[q.Method]++
		if q.Method == "callHierarchy/incomingCalls" || q.Method == "callHierarchy/outgoingCalls" {
			var p struct{ Item struct{ Name string } }
			if json.Unmarshal(q.Params, &p) != nil {
				t.Fatal(q)
			}
			if directions[q.Method] == nil {
				directions[q.Method] = map[string]bool{}
			}
			directions[q.Method][p.Item.Name] = true
		}
	}
	// Every successful Prepare alone requires one request and two frames. This
	// is a lower bound even without pricing any other lifecycle or relation IO.
	prepares := uint64(counts["textDocument/prepareCallHierarchy"])
	payload := observation
	if candidateFixtureCount() == 129 || hundredConfirmedFixture() {
		payload = readDenseObservation(t, filepath.Join(store, "partition-"+run+"-000000"), observation)
		verifySavedDenseRow(t, store, run, payload, observation)
	}
	var o struct {
		Traversal usage
	}
	var cur struct {
		TraversalMode                        string
		TraversalRequests, TraversalMessages uint64
		Charged, Ceiling                     [14]uint64
	}
	if json.Unmarshal(payload, &o) != nil || json.Unmarshal(read(filepath.Join(store, "inventory-folder-cursor-v2-"+run+".json")), &cur) != nil || rec.Traversal != o.Traversal || manifest.Traversal != o.Traversal || o.Traversal.Mode != "frozen-partition-admission-counts.v1" || o.Traversal.Grant != grantID || cur.TraversalMode != o.Traversal.Mode || cur.TraversalRequests != o.Traversal.Requests || cur.TraversalMessages != o.Traversal.Messages || cur.Charged[5] != 0 || cur.Charged[6] != 0 || cur.Ceiling[5] != 0 || cur.Ceiling[6] != 0 {
		t.Fatal("unbound traversal usage", cur, o)
	}
	var sends uint64
	for _, r := range requests {
		if r.ID != "" && r.ID != "null" {
			sends++
		}
	}
	t.Logf("traversal admissions requests=%d messages=%d; peer sends requests=%d envelopes=%d; prepares=%d", o.Traversal.Requests, o.Traversal.Messages, sends, len(requests), prepares)
	frames := bytes.Fields(read(logDir + ".wire"))
	t.Logf("all observed wire frames=%d", len(frames))
	if o.Traversal.Requests != sends || o.Traversal.Messages != uint64(len(frames)) {
		t.Fatal("unaccounted traffic", o.Traversal, sends, len(requests))
	}
	if counts["initialize"] != 1 || counts["shutdown"] != 1 || counts["textDocument/prepareCallHierarchy"] != candidateFixtureCount() {
		t.Fatal("provider lifecycle", counts)
	}
	m := "callHierarchy/outgoingCalls"
	if counts["textDocument/definition"] != len(names) || counts[m] != len(names) || counts["callHierarchy/incomingCalls"] != 0 {
		t.Fatal("wrong hierarchy work for restricted definitions", directions, counts)
	}
	for _, name := range names {
		if !directions[m][name] {
			t.Fatalf("missing outgoing request for %s", name)
		}
	}
}
