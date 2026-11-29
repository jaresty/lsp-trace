package managedprocess

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestOrdinaryLinuxPrepaidContext(t *testing.T) {
	end := time.Now().Add(time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), end)
	defer cancel()
	q, ok := QuoteOrdinaryLinuxV1(OrdinaryLinuxPolicyRequestV1{Version: OrdinaryLinuxPolicyV1, Backend: OrdinaryLinuxBackendV1, Target: OrdinaryLinuxQualifiedTargetV1, ExportAttempts: 4, Input: OrdinaryLinuxInputV1{IdentityPasses: 2}})
	if !ok {
		t.Fatal("quote")
	}
	calls := 0
	m := &Manager{available: true, linuxCandidate: true, ordinaryLinux: true, factory: func(context.Context, Spec) (*exec.Cmd, error) { calls++; return &exec.Cmd{Env: []string{}}, nil }}
	if _, _, _, e := prepareOwnedLinuxStart(m, ctx, Spec{Env: []string{}}); e == nil || calls != 0 {
		t.Fatal("missing prepayment reached factory")
	}
	legacy := &Manager{available: true, linuxCandidate: true, factory: m.factory}
	if _, e := legacy.OrdinaryLinuxPrepaidContextV1(ctx, legacy.PrivateProviderWindowProfile(), end, q); e == nil {
		t.Fatal("legacy owner admitted")
	}
	wrong := q
	wrong.Request.Target = "linux/arm64"
	if _, e := m.OrdinaryLinuxPrepaidContextV1(ctx, m.PrivateProviderWindowProfile(), end, wrong); e == nil {
		t.Fatal("target admitted")
	}
	bound, e := m.OrdinaryLinuxPrepaidContextV1(ctx, m.PrivateProviderWindowProfile(), end, q)
	if e != nil {
		t.Fatal(e)
	}
	b := privateProviderWindowFrom(bound)
	if len(b.exports.cells) != 4 || b.stderr != 65536 || b.deadline != end {
		t.Fatal("original pools")
	}
	if _, e = m.OrdinaryLinuxPrepaidContextV1(ctx, m.PrivateProviderWindowProfile(), end, q); e == nil {
		t.Fatal("unbound context replenished owner")
	}
	again, e := m.OrdinaryLinuxPrepaidContextV1(bound, m.PrivateProviderWindowProfile(), end, q)
	if e != nil || privateProviderWindowFrom(again) != b {
		t.Fatal("same owner", e)
	}
	if _, o := m.start(bound, Spec{Env: []string{}}, &bytes.Buffer{}); o.Kind == StartStarted || calls != 0 {
		t.Fatal("arbitrary stdout writer reached factory")
	}
	if _, _, _, e = prepareOwnedLinuxStart(m, bound, Spec{}); e == nil || calls != 0 {
		t.Fatal("nil frozen environment reached factory")
	}
	if _, _, _, e = prepareOwnedLinuxStart(m, bound, Spec{Env: []string{}}); e != nil || calls != 1 {
		t.Fatal("factory wiring", e)
	}
	p := &Process{privateWindow: b, linux: ordinaryNoEffectsLifecycleV1{}}
	if !b.bindLinuxExportProcessV1(p) || !p.prepareOrdinaryCleanupV1() || p.prepareOrdinaryCleanupV1() {
		t.Fatal("pre-start reservation")
	}
	b.deadline = time.Now().Add(-time.Second)
	cancel()
	if _, e = p.ReserveReapExportV1(2); e == nil {
		t.Fatal("generation substitution")
	}
	grant, e := p.ReserveReapExportV1(1)
	if e != nil || !grant.consume(p.linuxExportBindingV1(linuxExportCoordinatedV1, 1), linuxExportChildV1) {
		t.Fatal("preissued cleanup lost on expiry", e)
	}
	if _, e = p.ReserveReapExportV1(1); e == nil {
		t.Fatal("cleanup replay")
	}
	if b.exports.next != 1 {
		t.Fatal("implicit reservation after deadline")
	}
}

type ordinaryNoEffectsLifecycleV1 struct{}

func (ordinaryNoEffectsLifecycleV1) wait(context.Context) DeathObservation { return DeathObservation{} }
func (ordinaryNoEffectsLifecycleV1) observe() SurvivorObservation          { return SurvivorObservation{} }
func (ordinaryNoEffectsLifecycleV1) teardown(context.Context) TeardownObservation {
	return TeardownObservation{}
}
func (ordinaryNoEffectsLifecycleV1) reconcile(context.Context) TeardownObservation {
	return TeardownObservation{}
}
func (ordinaryNoEffectsLifecycleV1) close() ResourceObservation { return ResourceObservation{} }
func TestOrdinaryLinuxQualifiedConstructor(t *testing.T) {
	m, e := NewOrdinaryLinuxSupervisorV1(Options{StderrLimit: 65536})
	if (e == nil) != OrdinaryLinuxSupportedV1() {
		t.Fatal("target guard", e)
	}
	if e == nil {
		if !m.PrivateProviderWindowProfile().OrdinaryLinux || m.PrivateProviderWindowProfile().LocalDarwin {
			t.Fatal("backend")
		}
		if _, o := m.Start(context.Background(), Spec{Path: "/never-started", Env: []string{}}); o.Kind == StartStarted {
			t.Fatal("unprepaid start")
		}
	}
	if _, e = NewOrdinaryLinuxSupervisorV1(Options{StderrLimit: 65537}); e == nil {
		t.Fatal("retention overflow")
	}
}
