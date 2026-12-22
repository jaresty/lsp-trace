package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	inv "lsp-trace/inventory"
)

func TestInventoryReferenceOptionalPolicies(t *testing.T) {
	f := newReferenceFixture(t)
	if f.deps.MaxCarrierBytes != nil || f.deps.MaxObjectBytes != nil || f.deps.MaxReadBytes != nil {
		t.Fatal("fixture selected implicit policies")
	}
	meta := f.read(t, inv.Selection{})
	if meta.ReferencePolicies == nil || meta.ReferencePolicies.MaxCarrierBytes != nil || meta.ReferencePolicies.MaxObjectBytes != nil || meta.ReferencePolicies.MaxReadBytes != nil {
		t.Fatal("omitted policy state not visible")
	}
	f.packet(t, f.first(t), nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := inv.ReferenceBatch(ctx, nil, f.deps); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled input reached decode", err)
	}
	for _, name := range []string{"carrier", "object", "read"} {
		t.Run(name, func(t *testing.T) {
			d := f.deps
			zero := uint64(0)
			switch name {
			case "carrier":
				d.MaxCarrierBytes = &zero
			case "object":
				d.MaxObjectBytes = &zero
			case "read":
				d.MaxReadBytes = &zero
			}
			if _, err := inv.ReopenReference(f.path, d); !errors.Is(err, inv.ErrReferenceLimit) {
				t.Fatal("explicit zero accepted", err)
			}
		})
	}
	d := f.deps
	d.MaxCarrierBytes = referenceTestLimit(uint64(len(f.raw) - 1))
	if _, err := inv.ReferenceBatch(context.Background(), f.raw, d); !errors.Is(err, inv.ErrReferenceLimit) {
		t.Fatal("input carrier limit", err)
	}
	maxSource := uint64(0)
	for _, s := range f.retained.Sources {
		if s.Object.ByteLength > maxSource {
			maxSource = s.Object.ByteLength
		}
	}
	if f.retained.State.ByteLength <= maxSource {
		t.Fatal("fixture lacks larger aggregate native state")
	}
	d = f.deps
	d.MaxObjectBytes = &maxSource
	before := 0
	for _, count := range f.store.publishes {
		before += count
	}
	if _, err := inv.ReferenceBatch(context.Background(), f.raw, d); !errors.Is(err, inv.ErrReferenceLimit) {
		t.Fatal("native state object escaped quota", err)
	}
	after := 0
	for _, count := range f.store.publishes {
		after += count
	}
	if before != after {
		t.Fatal("over-limit object published before preflight")
	}
}
func TestInventoryReferenceOptionalPolicyFlags(t *testing.T) {
	f := newReferenceFixture(t)
	call := func(flags []string, selection string) (int, inv.View, string) {
		t.Helper()
		args := []string{"--artifact-store", f.root}
		args = append(args, flags...)
		args = append(args, "read", f.path, string(f.run), "-")
		var out, stderr bytes.Buffer
		code := runInventory(context.Background(), args, strings.NewReader(selection), &out, &stderr)
		var view inv.View
		if code == 0 {
			if err := json.Unmarshal(out.Bytes(), &view); err != nil {
				t.Fatal(err)
			}
		}
		return code, view, stderr.String()
	}
	code, view, msg := call(nil, `{"Export":{}}`)
	if code != 0 || view.ReferencePolicies == nil || view.ReferencePolicies.MaxCarrierBytes != nil || view.ReferencePolicies.MaxObjectBytes != nil || view.ReferencePolicies.MaxReadBytes != nil {
		t.Fatal("artifact-store alone selected quota", code, msg)
	}
	for _, flag := range []string{"--carrier-max-bytes", "--source-object-max-bytes", "--source-read-max-bytes"} {
		t.Run(flag, func(t *testing.T) {
			code, _, msg := call([]string{flag, "1"}, `{"Export":{}}`)
			if code == 0 || !strings.Contains(msg, inv.ErrReferenceLimit.Error()) {
				t.Fatal("individual limit ignored", code, msg)
			}
			quota := uint64(f.batch.Reference.Acquisition.Bytes)
			for _, id := range view.ReferenceGlobalDependencies {
				quota += id.ByteLength
			}
			code, bounded, msg := call([]string{flag, strconv.FormatUint(quota, 10)}, `{"Export":{}}`)
			if code != 0 {
				t.Fatal("explicit admitted quota", msg)
			}
			p := bounded.ReferencePolicies
			var actual *uint64
			switch flag {
			case "--carrier-max-bytes":
				actual = p.MaxCarrierBytes
				if p.MaxObjectBytes != nil || p.MaxReadBytes != nil {
					t.Fatal("other quotas invented")
				}
			case "--source-object-max-bytes":
				actual = p.MaxObjectBytes
				if p.MaxCarrierBytes != nil || p.MaxReadBytes != nil {
					t.Fatal("other quotas invented")
				}
			case "--source-read-max-bytes":
				actual = p.MaxReadBytes
				if p.MaxCarrierBytes != nil || p.MaxObjectBytes != nil {
					t.Fatal("other quotas invented")
				}
			}
			if actual == nil || *actual != quota {
				t.Fatal("supplied policy state lost")
			}
			for _, value := range []string{"0", "-1", "not-a-number", "18446744073709551616"} {
				var out, stderr bytes.Buffer
				args := []string{"--artifact-store", f.root, flag, value, "--help"}
				if code := runInventory(context.Background(), args, nil, &out, &stderr); code == 0 || !strings.Contains(stderr.String(), inv.ErrReferenceLimit.Error()) {
					t.Fatal("invalid explicit flag accepted", flag, value, stderr.String())
				}
			}
		})
	}
}
