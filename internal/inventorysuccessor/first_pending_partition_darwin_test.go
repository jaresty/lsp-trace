package inventorysuccessor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/runtimeprofile"
	"lsp-trace/sessionruntime"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func prototypeInputs(t *testing.T, path string) (PrivateDiscoveryBindingV2, sessionruntime.PrivateDiscoveryConstruction, string) {
	t.Helper()
	sel, e := runtimeprofile.Validate(runtimeprofile.Selector{TrustDomain: "test", Workspace: path, Profile: "go", EnvironmentReference: "offline"})
	if e != nil {
		t.Fatal(e)
	}
	end := time.Now().Add(10 * time.Second)
	limits := NewInventoryNativeProfileV1().Limits
	c := sessionruntime.PrivateDiscoveryConstruction{Start: sessionruntime.StartRequest{Profile: runtimeprofile.Resolve(sel), Deadline: end}, Members: []sessionruntime.PrivateDiscoveryMember{{Path: "a.go", URI: "file://" + path + "/a.go", LanguageID: "go"}}, Deadline: end, Limits: limits}
	m, r := PrivateDiscoveryConstructionIdentityV2(c)
	b := PrivateDiscoveryBindingV2{Revision: "e1b9c3b13ace77cd015ebe0f6c4bfe63d970ba73", PlanIdentity: hashLabelV2("plan"), DenominatorDigest: hashLabelV2("den"), MemberDigest: m, Workspace: path, RuntimeFingerprint: r, Deadline: end, Limits: limits}
	return b, c, hashLabelV2("one-paid-partition")
}

func TestFirstPendingOrders(t *testing.T) {
	ctx := context.Background()
	kill := os.Getenv("FIRST_PENDING_KILL")
	if kill != "" {
		path := os.Getenv("FIRST_PENDING_ROOT")
		r, e := publication.OpenRoot(path)
		if e != nil {
			t.Fatal(e)
		}
		b, _, a := prototypeInputs(t, path)
		op, e := provisionLocalFolder(ctx, r, b, a, true, func(stage string) error {
			if stage == kill {
				syscall.Kill(os.Getpid(), syscall.SIGKILL)
			}
			return nil
		})
		if e == nil {
			_ = op.Complete(ctx)
		}
		t.Fatal("child survived", e)
	}
	for _, stage := range []string{"before-marker", "marker", "selected", "readback", "before-terminal", "terminal"} {
		for _, mode := range []string{"refuse", "kill"} {
			t.Run(stage+"/"+mode, func(t *testing.T) {
				r := readyTestRoot(t)
				path := r.Path()
				b, _, a := prototypeInputs(t, path)
				if mode == "kill" {
					cmd := exec.Command(os.Args[0], "-test.run=^TestFirstPendingOrders$")
					cmd.Env = append(os.Environ(), "FIRST_PENDING_KILL="+stage, "FIRST_PENDING_ROOT="+path)
					out, e := cmd.CombinedOutput()
					var x *exec.ExitError
					if !errors.As(e, &x) || x.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
						t.Fatalf("child: %v %s", e, out)
					}
				} else {
					cut := errors.New("lost acknowledgement")
					op, e := provisionLocalFolder(ctx, r, b, a, true, func(s string) error {
						if s == stage {
							return cut
						}
						return nil
					})
					if op.state != nil {
						e = op.Complete(ctx)
						if op.CompletionEvidence().record != nil {
							t.Fatal("unconfirmed completion")
						}
					}
					if e == nil {
						t.Fatal("unexpected returned authority")
					}
				}
				j := jobV2{StableID: hashLabelV2("local-folder-acquisition.v1/" + a)}
				marker := filepath.Join(path, initialSelectorV2(j))
				head := filepath.Join(path, currentSelectorV2(j))
				g, ge := os.ReadFile(marker)
				v, ve := os.ReadFile(head)
				if stage == "before-marker" {
					if !os.IsNotExist(ge) || !os.IsNotExist(ve) {
						t.Fatal("premarker write")
					}
					return
				}
				if ge != nil {
					t.Fatal(ge)
				}
				if stage == "marker" {
					if !os.IsNotExist(ve) {
						t.Fatal("marker selected prematurely")
					}
				} else {
					var sel partitionSelected
					want := "PENDING"
					if stage == "terminal" {
						want = "FAILED"
					}
					if ve != nil || json.Unmarshal(v, &sel) != nil || sel.Grant != digest(g) || sel.Disposition != want {
						t.Fatal("wrong selected state", sel, ve)
					}
					if e := os.Remove(head); e != nil {
						t.Fatal(e)
					}
				}
				for _, first := range []bool{true, false} {
					if op, e := provisionLocalFolder(ctx, r, b, a, first, nil); e == nil || op.state != nil {
						t.Fatal("missing selector reset", first)
					}
				}
				after, e := os.ReadFile(marker)
				if e != nil || !bytes.Equal(after, g) {
					t.Fatal("lost original marker")
				}
			})
		}
	}
}

func TestFirstPendingAdmissionAndTamper(t *testing.T) {
	for _, arm := range []string{"ready-control", "pending-control", "marker", "selector", "alias", "cancel"} {
		t.Run(arm, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			root := readyTestRoot(t)
			if e := publication.ConfigureStorage(ctx, root, 8<<20); e != nil {
				t.Fatal(e)
			}
			r, e := root.OpenPrivateChild("range", true)
			if e != nil {
				t.Fatal(e)
			}
			defer r.Close()
			b, c, a := prototypeInputs(t, r.Path())
			before, e := publication.ReadStorageStatus(ctx, root)
			if e != nil {
				t.Fatal(e)
			}
			op, e := provisionLocalFolder(ctx, r, b, a, arm != "ready-control", nil)
			if e != nil {
				t.Fatal(e)
			}
			after, e := publication.ReadStorageStatus(ctx, root)
			if e != nil {
				t.Fatal(e)
			}
			n := after.Reservations - before.Reservations
			t.Logf("storage reservations %d retired %d", n, after.RetirementReservedBytes-before.RetirementReservedBytes)
			if arm == "ready-control" {
				if n != 10 {
					t.Fatal(n)
				}
				return
			}
			if n != 2 || after.RetirementReservedBytes != before.RetirementReservedBytes {
				t.Fatal("admission mutations", n)
			}
			p := op.state.firstPending
			var g partitionOriginalGrant
			var j jobV2
			var auth authorizationV2
			if json.Unmarshal(p.grant, &g) != nil || parseV2(g.Job, &j) != nil || parseV2(g.Authorization, &auth) != nil {
				t.Fatal("invalid original")
			}
			charge, e := privateDiscoveryChargeV2(g.Binding, time.Unix(0, g.At))
			if e != nil || charge != g.Tranche || auth.MaxTranche != charge || auth.Ceiling != charge || g.Attempt != a || auth.Job != j.Identity || auth.Expires != b.Deadline.UnixNano() || g.Binding.DenominatorDigest != b.DenominatorDigest || g.Binding.MemberDigest != b.MemberDigest || g.Binding.PolicyDigest != digest(g.Job) {
				t.Fatal("incorrect original grant", e)
			}
			switch arm {
			case "pending-control":
				return
			case "cancel":
				cancel()
			case "alias":
				if e = os.Link(filepath.Join(r.Path(), p.marker), filepath.Join(r.Path(), "alias")); e != nil {
					t.Fatal(e)
				}
			default:
				name := p.marker
				if arm == "selector" {
					name = p.selected
				}
				if e = os.WriteFile(filepath.Join(r.Path(), name), []byte("{}"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			starts := 0
			c.NewStarter = func() (sessionruntime.Starter, error) { starts++; return nil, errors.New("must not start") }
			if op.Execute(ctx, c, func(context.Context, *sessionruntime.PrivateDiscoverySession) error { return nil }) == nil || starts != 0 || op.Complete(ctx) == nil {
				t.Fatal("effect or completion after refusal")
			}
		})
	}
}
