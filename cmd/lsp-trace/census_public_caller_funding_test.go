//go:build darwin

package main

import (
	"bytes"
	"errors"
	ai "lsp-trace/internal/applicationinventory"
	is "lsp-trace/internal/inventorysuccessor"
	"lsp-trace/internal/managedprocess"
	"lsp-trace/sessionruntime"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// Fixture envelope, not a measured output or authority to acquire. Each tiny
// one-function member may retain five family results. Bound the combined
// record and referenced bytes at 16 MiB per member, counting repeated objects.
// Exceeding this finite envelope must pause, never increase product defaults.
const publicMemberBytes, publicMemberObjects = 16 << 20, 1 + 5*3

func publicCallerFunding(t *testing.T) []string {
	t.Helper()
	batch, unit, ok := is.InventoryRetainedBatchQuoteV1(16)
	if !ok {
		t.Fatal("batch quote")
	}
	h := uint64(64 << 20)
	var vector [14]uint64
	for n := uint64(0); n < 17; n++ {
		prefix, pv, ok := is.InventoryRetainedHistoryQuoteV1(n, n*publicMemberBytes, n*publicMemberObjects)
		if !ok {
			t.Fatal("prefix quote", n)
		}
		h += batch + prefix
		for i := range vector {
			vector[i] += unit[i] + pv[i]
		}
	}
	units := uint64(17)
	for i, v := range vector {
		if unit[i] == 0 {
			if v != 0 {
				t.Fatal("unfundable coordinate", i)
			}
			continue
		}
		units = max(units, v/unit[i]+boolUnit(v%unit[i] != 0))
	}
	if h > 1<<40 || units > 1<<20 {
		t.Fatal("fixture exceeds parser bounds", h, units)
	}
	return []string{"--acquisition-queries", "16", "--acquisition-batches", strconv.FormatUint(units, 10), "--acquisition-bytes", strconv.FormatUint(h, 10)}
}
func boolUnit(x bool) uint64 {
	if x {
		return 1
	}
	return 0
}

// Follow ordinary returned argv, stopping at construction before reservation,
// Starter creation, native discovery, or any provider operation.
func TestPublicCallerFundedFirstDispatchNoLaunch(t *testing.T) {
	t.Setenv("HOME", censusF11ProtectedHome(t))
	t.Setenv(censusCallerFDEnv, "")
	t.Setenv(censusDurableCallerEnv, "")
	t.Setenv(censusDurableStoreEnv, "")
	source, parent := censusF11Source(t, 17)
	var out, diag bytes.Buffer
	args := append([]string{source, "--publication-root", parent}, publicCallerFunding(t)...)
	if code := runCensusWithDependencies(args, &out, &diag, productionCensusRunnerDependencies()); code != 0 {
		t.Fatal(code, diag.String())
	}
	var start censusOwnerView
	censusF11Decode(t, out.Bytes(), &start)
	acquire := censusOwnerArgv(start.Store, "acquire", start.RunID, start.Head)
	if start.Capability != "RETAINED_ACQUISITION_READY" || start.Enumeration == nil || start.Enumeration.Counts.Selected != 17 || start.Enumeration.Counts.NotSource != 1 || !reflect.DeepEqual(acquire, start.Operations["acquire"]) {
		t.Fatal("funded ordinary operations", start)
	}
	out.Reset()
	diag.Reset()
	calls := 0
	stop := func(b ai.InventoryNativeBatchV1, _ time.Time, _ *managedprocess.OrdinaryLinuxPreparationV1) (sessionruntime.PrivateDiscoveryConstruction, error) {
		calls++
		if !b.Retained || b.Head != start.Head || b.Ordinal != 0 || len(b.Members) != 1 || b.MaxQueries != 16 {
			t.Fatal("wrong funded first construction", b)
		}
		return sessionruntime.PrivateDiscoveryConstruction{}, errors.New("inert pre-reservation stop")
	}
	if code := runCensusOwnerOperationWithFactory(acquire[3:], nil, &out, &diag, stop); code != 1 || calls != 1 {
		t.Fatal("construction boundary", code, calls, diag.String())
	}
	var after censusOwnerView
	censusF11Decode(t, out.Bytes(), &after)
	if !reflect.DeepEqual(after, start) {
		t.Fatal("construction failure changed status", after)
	}
}

func TestPublicCallerFundingCoversRetainedRoute(t *testing.T) {
	args := publicCallerFunding(t)
	units, e := strconv.ParseUint(args[3], 10, 64)
	if e != nil {
		t.Fatal(e)
	}
	remaining, e := strconv.ParseUint(args[5], 10, 64)
	if e != nil {
		t.Fatal(e)
	}
	remaining -= 64 << 20
	h, v, ok := is.InventoryRetainedBatchQuoteV1(16)
	if !ok {
		t.Fatal("batch")
	}
	capacity := v
	for i := range capacity {
		capacity[i] *= units
	}
	for head := uint64(0); head < 17; head++ {
		p, pv, ok := is.InventoryRetainedHistoryQuoteV1(head, head*publicMemberBytes, head*publicMemberObjects)
		if !ok || remaining < h+p {
			t.Fatal("insufficient logical budget at member head", head)
		}
		remaining -= h + p
		for i := range capacity {
			if capacity[i] < v[i]+pv[i] {
				t.Fatal("insufficient vector at member head", head, i)
			}
			capacity[i] -= v[i] + pv[i]
		}
	}
	if remaining != 0 {
		t.Fatal("logical quote not exact for fixture envelope", remaining)
	}
}
