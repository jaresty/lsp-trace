package managedprocess

import (
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func ordinaryLinuxTestRequestV1() OrdinaryLinuxPolicyRequestV1 {
	return OrdinaryLinuxPolicyRequestV1{Version: OrdinaryLinuxPolicyV1, Backend: OrdinaryLinuxBackendV1, Target: OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 7, Input: OrdinaryLinuxInputV1{ArgumentEntries: 128, EnvironmentEntries: 256, MemberEntries: 16, ProviderEntries: 16, InputBytes: 1234, SerializedBytes: 5678, IdentityPasses: 1, StderrRetention: 4096}}
}
func TestOrdinaryLinuxPolicyV1ExactAndOneBelow(t *testing.T) {
	q, ok := QuoteOrdinaryLinuxV1(ordinaryLinuxTestRequestV1())
	if !ok {
		t.Fatal("quote rejected")
	}
	pools := []uint64{q.H, q.Work, q.CellStorage, q.CensusResponse, q.CensusWire, q.CensusRetained, q.CensusWork}
	fits := func(p []uint64) bool { return q.Fits(p[0], p[1], p[2], p[3], p[4], p[5], p[6]) }
	if !fits(pools) {
		t.Fatal("exact funding rejected")
	}
	for i := range pools {
		pools[i]--
		if fits(pools) {
			t.Fatalf("one-below pool %d admitted", i)
		}
		pools[i]++
	}
	q.H--
	if q.Fits(math.MaxUint64, math.MaxUint64, math.MaxUint64, math.MaxUint64, math.MaxUint64, math.MaxUint64, math.MaxUint64) {
		t.Fatal("modified quote admitted")
	}
}
func TestOrdinaryLinuxProfileReadLedger(t *testing.T) {
	for _, limit := range []uint64{1, 17, 4096, 65536} {
		// Two files, eight byte passes each, including each sentinel; 32 scalar sites.
		h := uint64(32) + 2*8*(limit+1)
		p := NewOrdinaryLinuxPreparationV1(2 * h)
		got, ok := p.ReserveProfileReadV1()
		if !ok || got != limit || p.remaining != h {
			t.Fatal("independent exact subaccount", limit, got, p.remaining)
		}
		short := NewOrdinaryLinuxPreparationV1(2*h - 1)
		got, ok = short.ReserveProfileReadV1()
		if ok && got >= limit {
			t.Fatal("one below admitted same file cap")
		}
	}
	p := NewOrdinaryLinuxPreparationV1(127)
	before := p.remaining
	if _, ok := p.ReserveProfileReadV1(); ok || p.remaining != before {
		t.Fatal("unfunded profile phase")
	}
}

func TestOrdinaryLinuxPolicyV1IndependentLedger(t *testing.T) {
	r := ordinaryLinuxTestRequestV1()
	q, ok := QuoteOrdinaryLinuxV1(r)
	if !ok {
		t.Fatal("quote rejected")
	}
	// Independent literal counts from the current named producer/export sites.
	entries := uint64(2 + 8 + 3 + 6 + 1 + 1 + 3 + 1 + 2 + 3 + 2 + 1 + 1 + 3 + 7 + 14 + 1 + 2 + 3*(1+1+1+2))
	// Independent Execute(4 copies) + command(2 copies), all descriptor slots;
	// stderr admissions/read validation/delivery/retention/loop/close sites.
	entries += 12 + 6 + 2*128 + 2*256 + 3*16 + 16 + 1
	entries += 17*9 + 16 + 16*5 + 16 + 16*9 + 16*11 + 17*3 + 16*2 + 1
	entries += 3 + 34 + 74 + r.ExportAttempts*(1+11+24+1+1+1+4)
	bytes := (r.Input.InputBytes+4*r.Input.SerializedBytes)*r.Input.IdentityPasses + (r.ExportAttempts+1)*r.Input.StderrRetention + 4096 + q.CellStorage
	if q.Entries != entries || q.BytePasses != bytes || q.H != entries+bytes || q.Work != 32*(entries+bytes) {
		t.Fatalf("ledger mismatch: %+v", q)
	}
	if q.ExportCaptures != 3+7 || q.ExportJoins != 34+7*11 || q.ExportOperands != 74+7*24 {
		t.Fatal("history/export overlap")
	}
	const observations, records, dirs = 2, 1025, 32
	ops := uint64(observations * (7 + 6*records + dirs))
	closes := uint64(observations * (1 + 2*records))
	clocks := 2*(ops-closes) + 2*observations
	directoryEntries := uint64(observations * dirs * ((4096 + 23) / 24))
	raw := uint64(observations * (dirs*4096 + records*4097))
	if q.CensusResponse != raw || q.CensusWire != raw || q.CensusRetained != 65536 || q.CensusWork != 32*(raw+65536)+64*ops+256*directoryEntries+clocks {
		t.Fatal("census quote changed")
	}
}
func TestOrdinaryLinuxPreparationV1(t *testing.T) {
	for _, tc := range []struct {
		name      string
		env, want []string
	}{
		{"inherit", nil, []string{"A=ambient", "P=profile"}},
		{"empty", []string{}, []string{"P=profile"}},
		{"explicit", []string{"A=explicit"}, []string{"A=explicit", "P=profile"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := Spec{Path: "/provider", Args: []string{"arg"}, Dir: "/workspace", Env: tc.env}
			ambient, profile := []string{"A=ambient"}, []string{"P=profile"}
			env := tc.env
			if env == nil {
				env = ambient
			}
			bytes := uint64(len(spec.Path) + len(spec.Dir) + 3 + len(profile[0]))
			for _, v := range env {
				bytes += uint64(len(v))
			}
			h, ok := OrdinaryLinuxPreparationQuoteV1(uint64(2+len(spec.Args)+len(env)+len(profile)), bytes)
			if !ok {
				t.Fatal("quote")
			}
			if _, ok := NewOrdinaryLinuxPreparationV1(h-1).FreezeSpec(spec, ambient, profile, bytes); ok {
				t.Fatal("one-below preparation admitted")
			}
			p := NewOrdinaryLinuxPreparationV1(h)
			got, ok := p.FreezeSpec(spec, ambient, profile, bytes)
			if !ok || !reflect.DeepEqual(got.Env, tc.want) {
				t.Fatalf("environment: %#v %v", got, ok)
			}
			ambient[0] = "changed"
			profile[0] = "changed"
			spec.Args[0] = "changed"
			if !reflect.DeepEqual(got.Env, tc.want) || got.Args[0] != "arg" {
				t.Fatal("borrowed inputs")
			}
			if _, ok := p.FreezeSpec(spec, ambient, profile, bytes); ok {
				t.Fatal("preparation replay")
			}
		})
	}
	p := NewOrdinaryLinuxPreparationV1(100)
	got, ok := p.FreezeSpec(Spec{Env: []string{}}, nil, nil, 0)
	if !ok || got.Env == nil || len(got.Env) != 0 {
		t.Fatal("empty became inheritance")
	}
}
func TestOrdinaryLinuxPreparationV1BoundsAndRace(t *testing.T) {
	for _, spec := range []Spec{{Args: make([]string, 129)}, {Env: make([]string, 257)}, {Env: []string{strings.Repeat("a", 8193)}}, {Path: "bad\x00path"}} {
		if _, ok := NewOrdinaryLinuxPreparationV1(1<<30).FreezeSpec(spec, nil, nil, 1<<20); ok {
			t.Fatal("invalid input admitted")
		}
	}
	if _, ok := NewOrdinaryLinuxPreparationV1(1<<30).FreezeSpec(Spec{}, make([]string, 256), []string{"P=1"}, 1<<20); ok {
		t.Fatal("combined overflow admitted")
	}
	if _, ok := OrdinaryLinuxPreparationQuoteV1(math.MaxUint64, 1); ok {
		t.Fatal("entry overflow")
	}
	if _, ok := OrdinaryLinuxPreparationQuoteV1(1, math.MaxUint64); ok {
		t.Fatal("byte overflow")
	}
	p := NewOrdinaryLinuxPreparationV1(100)
	var count atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := p.FreezeSpec(Spec{Env: []string{}}, nil, nil, 0); ok {
				count.Add(1)
			}
		}()
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatalf("preparation uses: %d", count.Load())
	}
}

func TestOrdinaryLinuxPolicyV1RejectsVersionsTargetsOverflow(t *testing.T) {
	cases := []func(*OrdinaryLinuxPolicyRequestV1){
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Version = "v0" },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Backend = "darwin" },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Target = "linux/arm64" },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.ExportAttempts = 0 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.ExportAttempts = math.MaxUint64 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.InputBytes = math.MaxUint64 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.IdentityPasses = math.MaxUint64 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.SerializedBytes = 4<<20 + 1 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.ArgumentEntries = 129 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.MemberEntries = 17 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.ProviderEntries = 17 },
		func(r *OrdinaryLinuxPolicyRequestV1) { r.Input.EnvironmentEntries = 257 },
	}
	for n, change := range cases {
		r := ordinaryLinuxTestRequestV1()
		change(&r)
		if _, ok := QuoteOrdinaryLinuxV1(r); ok {
			t.Fatalf("invalid case %d admitted", n)
		}
	}
}
