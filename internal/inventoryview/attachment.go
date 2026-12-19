package inventoryview

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// AttachmentSelection is untrusted local input selection, not authentication.
// Manifest contains the complete selected manifest, including unprojected fields.
type AttachmentSelection struct {
	Snapshot, RunID, Anchor string
	Manifest                json.RawMessage
}

// SelectAttachment opens only path. It never reads a store, backing object or URI.
func SelectAttachment(path, anchor, expectedSnapshot string) (AttachmentSelection, error) {
	var selected AttachmentSelection
	b, err := hex.DecodeString(expectedSnapshot)
	if err != nil || len(b) != 32 || expectedSnapshot != strings.ToLower(expectedSnapshot) {
		return selected, errors.New("attachment requires a 64 lowercase SHA256 snapshot")
	}
	raw, snapshot, err := read(path)
	if err != nil {
		return selected, err
	}
	if snapshot != expectedSnapshot {
		return selected, errors.New("snapshot mismatch: inventory bytes changed")
	}
	in, err := validate(raw)
	if err != nil {
		return selected, err
	}
	if in.members[anchor] == nil {
		return selected, errors.New("unknown symbol anchor")
	}
	id, _, err := in.identity(anchor)
	if err != nil {
		return selected, err
	}
	if id["state"] != "retained" {
		return selected, errors.New("attachment requires an available supported root manifest")
	}
	run := str(raw["RunID"])
	if strings.TrimSpace(run) == "" {
		return selected, errors.New("attachment requires inventory RunID")
	}
	manifest, err := json.Marshal(in.traces[anchor])
	if err != nil {
		return selected, err
	}
	return AttachmentSelection{Snapshot: snapshot, RunID: run, Anchor: anchor, Manifest: manifest}, nil
}

const consumerAttachmentHint = "Preferred for narrow read-only explanation: published actual-schema-V4 consumer contract; replace STORE with the owned store path. Offline navigation opens one inventory file only. Legacy inventory-context remains separate inspection under its original rules."

func consumerAttachmentArgv(path, anchor, snapshot string) []string {
	return []string{"lsp-trace", "census", "durable", "inventory-consumer", path, anchor, "--store", "STORE", "--snapshot", snapshot}
}

func attachmentArgv(path, anchor, snapshot string) []string {
	return []string{"lsp-trace", "census", "durable", "inventory-context", path, anchor, "--store", "STORE", "--snapshot", snapshot}
}

const attachmentHint = "Optional explicit store attachment: replace STORE with the exact owned store path. This offline reader opens no store. Complete-manifest correspondence does not authenticate inventory prose or whole published inventory bytes."
