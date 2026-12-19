//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/inventoryview"
)

const censusInventoryContextUsage = "census durable inventory-context FILE ANCHOR --store STORE --snapshot HASH"

func parseCensusInventoryContextArgs(args []string) (file, anchor, store, snapshot string, err error) {
	bad := func() (string, string, string, string, error) {
		return "", "", "", "", errors.New(censusInventoryContextUsage)
	}
	if len(args) != 6 || args[0] == "" || args[1] == "" {
		return bad()
	}
	file, anchor = args[0], args[1]
	for i := 2; i < len(args); i += 2 {
		if strings.TrimSpace(args[i+1]) == "" {
			return bad()
		}
		switch args[i] {
		case "--store":
			if store != "" {
				return bad()
			}
			store = args[i+1]
		case "--snapshot":
			if snapshot != "" {
				return bad()
			}
			snapshot = args[i+1]
		default:
			return bad()
		}
	}
	b, e := hex.DecodeString(snapshot)
	if store == "" || e != nil || len(b) != 32 || snapshot != strings.ToLower(snapshot) {
		return bad()
	}
	return
}

func runCensusInventoryContext(args []string, out, diagnostic io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(diagnostic, "inventory-context:", inventoryview.DisplaySafe(err.Error()))
		return 1
	}
	file, anchor, explicit, snapshot, err := parseCensusInventoryContextArgs(args)
	if err != nil {
		return fail(err)
	}
	selected, err := inventoryview.SelectAttachment(file, anchor, snapshot)
	if err != nil {
		return fail(err)
	}
	root, directory, err := openSelectedCensusStore("", explicit)
	if err != nil {
		return fail(err)
	}
	defer root.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := ai.DurableStore{Root: root, Directory: directory}
	if err = writeCensusInventoryContext(ctx, censusNativeContextReader{store}, selected, directory, out); err != nil {
		return fail(err)
	}
	return 0
}

// Narrow injection seam: the production implementation always uses native
// verified packets, the native retained-manifest parser and existing assignment.
type censusContextReader interface {
	Work(context.Context, string) (ai.WorkManifest, error)
	Task(context.Context, string, string) (ai.DurableTask, error)
	record(context.Context, ai.DurableTask, ai.RecordWork) (censusContextRecord, error)
}
type censusContextRecord struct {
	Schema     string
	Manifest   json.RawMessage
	NodeID     string
	Binding    ai.RecordBinding
	Operations map[string][]string
}
type censusNativeContextReader struct{ ai.DurableStore }

func (s censusNativeContextReader) record(ctx context.Context, t ai.DurableTask, r ai.RecordWork) (censusContextRecord, error) {
	var out censusContextRecord
	p, err := s.RecordPacket(ctx, r.Binding)
	if err != nil {
		return out, err
	}
	if p.Binding != r.Binding {
		return out, ai.ErrDurableInventory
	}
	m, err := sc.ParseRetainedWorkspaceReferenceEvidence(p.Evidence, t.RunID, r.Binding.LeadID)
	if err != nil {
		return out, err
	}
	assignment, err := censusAssignRecord(t, r, p)
	if err != nil {
		return out, err
	}
	// Keep original complete JSON, not a lossy typed projection. The native parser
	// above has checked canonical schema bytes and all local identity joins.
	var evidence struct {
		Trace  json.RawMessage
		Schema string
	}
	if err = json.Unmarshal(p.Evidence, &evidence); err != nil {
		return out, err
	}
	return censusContextRecord{Schema: evidence.Schema, Manifest: evidence.Trace, NodeID: m.Root.NodeID, Binding: p.Binding, Operations: assignment.Assignment.Operations}, nil
}

type censusInventoryContextHandoff struct {
	Version, Snapshot, Anchor, RunID, TaskID, Phase, Status string
	Binding                                                 ai.RecordBinding
	NodeID                                                  string
	CanSubmit                                               bool
	Qualification, Instructions                             string
	Operations                                              map[string][]string
}

// JSON numbers remain exact lexical values, never rounded through float64.
// Object key order is immaterial; missing/null, arrays and array order differ.
func censusContextJSON(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing manifest JSON")
	}
	return value, nil
}

func writeCensusInventoryContext(ctx context.Context, reader censusContextReader, selected inventoryview.AttachmentSelection, store string, out io.Writer) error {
	if ctx == nil {
		return ai.ErrDurableInventory
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	work, err := reader.Work(ctx, selected.RunID)
	if err != nil {
		return err
	}
	task := work.Task
	if task.RunID != selected.RunID || task.TaskID == "" || task.Phase != "Published" || task.Status != "PUBLISHED" {
		return errors.New("attachment requires the same published run and current task")
	}
	wanted, err := censusContextJSON(selected.Manifest)
	if err != nil {
		return err
	}
	var match censusContextRecord
	matches := 0
	for _, r := range work.Records {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Native Work leaves absent/unprepared bindings zero-valued. Never infer one
		// from a name or position, and never silently ignore a malformed nonzero one.
		if r.Binding == (ai.RecordBinding{}) {
			continue
		}
		if r.Binding.RunID != selected.RunID || r.Binding.Index != r.Index || r.Binding.LeadID != r.LeadID {
			return ai.ErrDurableInventory
		}
		record, err := reader.record(ctx, task, r)
		if err != nil {
			return err
		}
		if record.Binding != r.Binding {
			return ai.ErrDurableInventory
		}
		candidate, err := censusContextJSON(record.Manifest)
		if err != nil {
			return err
		}
		if reflect.DeepEqual(wanted, candidate) {
			matches++
			match = record
		}
	}
	if matches != 1 {
		return fmt.Errorf("attachment requires exactly one complete manifest match; found %d", matches)
	}
	handoff := censusInventoryContextHandoff{
		Version: "lsp-trace.census-inventory-context.v1", Snapshot: selected.Snapshot, Anchor: selected.Anchor, RunID: task.RunID, TaskID: task.TaskID, Phase: task.Phase, Status: task.Status,
		Binding: match.Binding, NodeID: match.NodeID, CanSubmit: false,
		Qualification: "Unique complete retained-manifest correspondence in the explicitly selected store; not authentication of arbitrary local inventory prose or verification of whole published inventory-byte identity. Portable inventory copies are permitted. Retained source remains ANALYZED_VERSION_UNVERIFIED; no semantic acceptance, completeness or absence claim.",
		Instructions:  "For record-view and record-read, send Binding itself on stdin, not {Binding:...} or this handoff, then close stdin. For implementation navigation, start with record_dependencies and follow its concrete member and member-info argv for exact target source and qualifiers. Read record_root and record_manifest and original Assignment.RetainedInstructions; historical V3 still requires complete shared context. Use record_relations and record_members as fallback for broader evidence, then record_member plus record_member_info. Replace MEMBER_ID with an exact returned NodeID, never a name. Follow each view's NextOperation until its end; retain Binding on stdin. Execute argv as arguments, not interpolated shell text. Store reads spend accounting (including failed or repeated reads) but never renew a semantic lease. No answer or submission is authorized. Task observation is not a reservation; stop on a changed task.",
		Operations:    map[string][]string{},
	}
	for name, argv := range match.Operations {
		switch name {
		case "record_packet", "current_task", "work", "record_read", "record_root", "record_manifest", "record_dependencies", "record_members", "record_member", "record_member_info", "record_relations", "record_member_relations", "record_facets", "record_all_relations", "record_partition":
			// Defense in depth: an allowlisted label must also be a native read argv.
			if len(argv) < 5 || argv[0] != "lsp-trace" || argv[1] != "census" || argv[2] != "durable" || argv[4] != task.RunID {
				return ai.ErrDurableInventory
			}
			switch argv[3] {
			case "record-packet", "task", "work", "record-read", "record-view":
			default:
				return ai.ErrDurableInventory
			}
			handoff.Operations[name] = censusPinOperation(argv, "--store", store)
		}
	}
	raw, err := json.Marshal(handoff)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if len(raw) > inventoryview.MaxOutput {
		return errors.New("inventory-context exceeds 48KiB output bound")
	}
	current, err := reader.Task(ctx, task.RunID, task.TaskID)
	if err != nil {
		return err
	}
	if current.RunID != task.RunID || current.TaskID != task.TaskID || current.Phase != task.Phase || current.Status != task.Status {
		return errors.New("task changed during attachment; observe again")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	n, err := out.Write(raw)
	if err == nil && n != len(raw) {
		return io.ErrShortWrite
	}
	return err
}
