//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	ai "lsp-trace/internal/applicationinventory"
	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/inventoryview"
)

const censusConsumerVersion = "lsp-trace.census-inventory-consumer.v1"
const censusConsumerInstructions = "Read context, root and dependencies; follow every native NextOperation until Next=Total. Read target member bodies AND member-info critical to each claim, using exact NodeID, never names. Disclose unread helpers and all unshown evidence; selected dependencies are not all dependencies. Send Binding itself on stdin and close stdin; execute argv as arguments, not shell interpolation. Raw legacy inspection remains separately governed by its old instructions and is not a prerequisite for narrow consumer interpretation. No full-manifest human-reading obligation is imposed by this consumer contract. Native reads spend accounting, including failed and repeated reads; they do not renew a semantic lease. Authority=0; Accepted=false; Completeness=UNKNOWN; Absence=PROHIBITED; ANALYZED_VERSION_UNVERIFIED. Feature identity and consumer purpose remain unresolved. No runtime, authenticity, completeness or acceptance upgrade. No answer or submission is authorized. Task observation is not a reservation; stop on a changed task."

type censusConsumerCapture struct {
	censusContextReader
	schemas map[ai.RecordBinding]string
}

func (r censusConsumerCapture) record(ctx context.Context, t ai.DurableTask, w ai.RecordWork) (censusContextRecord, error) {
	v, e := r.censusContextReader.record(ctx, t, w)
	if e == nil {
		r.schemas[v.Binding] = v.Schema
	}
	return v, e
}

func censusConsumerArgv(binding ai.RecordBinding, task, section, member, offset, format, store string) []string {
	return []string{"lsp-trace", "census", "durable", "consumer-view", binding.RunID, task, section, member, offset, format, "--store", store}
}

// Reuse the legacy complete-manifest matching and final-task validation, but
// never serialize its authoring-oriented instructions to the consumer.
func writeCensusInventoryConsumer(ctx context.Context, reader censusContextReader, selected inventoryview.AttachmentSelection, store string, out io.Writer) error {
	capture := censusConsumerCapture{reader, make(map[ai.RecordBinding]string)}
	var staging bytes.Buffer
	if err := writeCensusInventoryContext(ctx, capture, selected, store, &staging); err != nil {
		return err
	}
	var h censusInventoryContextHandoff
	if err := json.Unmarshal(staging.Bytes(), &h); err != nil {
		return err
	}
	if capture.schemas[h.Binding] != sc.RetainedWorkspaceEvidenceVersionV4 {
		return ai.ErrDurableInventory
	}
	h.Version = censusConsumerVersion
	h.Instructions = censusConsumerInstructions
	legacy := h.Operations
	h.Operations = map[string][]string{}
	for _, section := range []string{"context", "root", "dependencies"} {
		h.Operations[section] = censusConsumerArgv(h.Binding, h.TaskID, section, "-", "0", "text", store)
	}
	for _, section := range []string{"member", "member-info"} {
		h.Operations[section] = censusConsumerArgv(h.Binding, h.TaskID, section, "MEMBER_ID", "0", "text", store)
	}
	for _, name := range []string{"record_packet", "record_manifest", "record_read"} {
		if argv := legacy[name]; argv != nil {
			h.Operations["legacy_inspection_"+name] = argv
		}
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if len(raw) > inventoryview.MaxOutput {
		return ai.ErrDurableInventory
	}
	current, err := reader.Task(ctx, h.RunID, h.TaskID)
	if err != nil {
		return err
	}
	if current.RunID != h.RunID || current.TaskID != h.TaskID || current.Phase != "Published" || current.Status != "PUBLISHED" {
		return ai.ErrDurableInventory
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	n, err := out.Write(raw)
	if err == nil && n != len(raw) {
		return io.ErrShortWrite
	}
	return err
}
func runCensusInventoryConsumer(args []string, out, diagnostic io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintln(diagnostic, "inventory-consumer:", inventoryview.DisplaySafe(err.Error()))
		return 1
	}
	file, anchor, explicit, snapshot, err := parseCensusInventoryContextArgs(args)
	if err != nil {
		return fail(fmt.Errorf("census durable inventory-consumer FILE ANCHOR --store STORE --snapshot HASH"))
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
	if err = writeCensusInventoryConsumer(ctx, censusNativeContextReader{ai.DurableStore{Root: root, Directory: directory}}, selected, directory, out); err != nil {
		return fail(err)
	}
	return 0
}
