//go:build darwin || linux

package privatehostproductv3

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	pilot "lsp-trace/internal/censuslineagepilot"
)

// Build only the history read by latestReport. No acquisition, continuation,
// or host process is involved. Reopening the ledger incurs a real reservation.
func populatedPrior(t *testing.T, c Config, s *store) Report {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(filepath.Dir(c.Store), "ledger")
	check(os.Mkdir(dir, 0700))
	ledger, err := pilot.CreatePageLedgerPrivateV3(t.Context(), dir, c.Application, c.Exchange)
	check(err)
	gen, tip, _ := ledger.Tip()
	check(ledger.Close())
	ledger, err = pilot.OpenPageLedgerPrivateV3(t.Context(), dir, c.Application, c.Exchange, gen, tip)
	check(err)
	gen, tip, charge := ledger.Tip()
	check(ledger.Close())
	if charge.Work == 0 || gen == 0 {
		t.Fatal("missing reservation")
	}
	m := pilot.RetainedPageCheckpointManifestPrivateV3{Schema: "lsp-trace.retained-page-checkpoint.private.v3.1", Profile: pilot.RetainedCheckpointProfilePrivateV3, PreparationRevision: pilot.RetainedCheckpointPreparationRevisionPrivateV3, Application: c.Application, ScopeSHA256: c.ScopeSHA256, FeatureIdentity: "UNRESOLVED", SourceCompleteness: "UNKNOWN", AbsenceInference: "PROHIBITED", Targets: uint64(c.Requested), LedgerGeneration: gen, LedgerTip: tip, Allowance: c.Exchange, Charged: charge, NextBatch: 1}
	m.Revision.Policy.ConfigSHA256 = c.ProducerConfigSHA256
	p, err := s.load(c)
	check(err)
	p.LastCheckpoint = mustJSON(m)
	cp := pilot.Digest(p.LastCheckpoint)
	r := Report{Status: "PROVISIONAL", Application: c.Application, ConfigSHA256: ConfigDigest(c), CheckpointSHA256: cp, LedgerTip: tip, LedgerGeneration: gen, NextBatch: 1, Spend: Spend{PolicyReservation: charge, Excluded: []string{"original source enumeration/acquisition/session", "caller bootstrap verification budget (separate)", "model inference billing/tokens/host orchestration", "application-store/report IO not fully reserved"}}}
	_, r = ordinaryCountReport(c, r, 1, 0, c.Requested-1)
	v := &r.Candidates[0]
	v.Target = "0" // ordinaryCountReport supplies InputID input/0
	body := ownBody{Target: v.Target, NodeID: "node", Body: v.Quote, OwnBodySHA256: pilot.Digest([]byte(v.Quote))}
	obs := preparedObservation{InputID: "input", Checkpoint: cp, Bodies: []ownBody{body}}
	for i := range obs.References {
		obs.References[i] = pilot.Digest([]byte(fmt.Sprintf("prepared-%d", i)))
	}
	for i := range obs.RawReferences {
		obs.RawReferences[i] = pilot.Digest([]byte(fmt.Sprintf("raw-%d", i)))
	}
	refs := append([]string{obs.References[2], obs.References[1], obs.References[0], body.NodeID, body.OwnBodySHA256}, obs.RawReferences[:]...)
	for i, ref := range refs {
		v.EvidenceRefs[i] = ref
		v.Evidence[i].Ref = ref
	}
	q := Task{Application: c.Application, ScopeSHA256: c.ScopeSHA256, ConfigSHA256: ConfigDigest(c), Protocol: Protocol, Revision: 1, MaxRequestBytes: c.MaxRequestBytes, MaxResponseBytes: c.MaxResponseBytes, Target: v.Target, InputID: v.InputID, Attempt: "grant-1/batch-0/item-0", InputFamily: pilot.RetainedCheckpointProfilePrivateV3, PreparedSHA256: obs.References[2], OriginalRawReferences: obs.RawReferences, CheckpointSHA256: cp, Body: body.Body, OwnBodySHA256: body.OwnBodySHA256}
	for i, role := range []string{"interpreter", "reviewer"} {
		q.Role = role
		q.Sequence = uint64(i + 1)
		q.RequestDigest = ""
		q.RequestDigest = pilot.Digest(mustJSON(q))
		check(s.claim(q))
		a := Response{Protocol: Protocol, RequestDigest: q.RequestDigest, Label: v.WorkingLabel, Explanation: v.Explanation, Alternative: v.Alternatives[0], RejectionCondition: v.RejectionCondition, Quote: v.Quote, End: v.QuoteEnd, Supported: i == 1}
		check(s.response(q, a))
		p.Calls++
		p.RequestBytes += len(mustJSON(q))
		p.ResponseBytes += len(mustJSON(a))
		q.Proposal = &a
	}
	p.Observations = []preparedObservation{obs}
	p.Candidates = r.Candidates
	p.LastStatus = r.Status
	p.CompletedBatches = 1
	check(s.save(p))
	r.Spend.RequestBytes = p.RequestBytes
	r.Spend.ResponseBytes = p.ResponseBytes
	check(s.deliver(&r))
	return r
}

func TestPopulatedPriorPublication(t *testing.T) {
	for _, mode := range []string{"valid", "candidate", "checkpoint", "reservation", "config", "status"} {
		t.Run(mode, func(t *testing.T) {
			c := testConfig(t)
			s, err := openStore(c)
			if err != nil {
				t.Fatal(err)
			}
			first := populatedPrior(t, c, s)
			later := first
			switch mode {
			case "candidate":
				later.Candidates = append([]Candidate(nil), first.Candidates...)
				later.Candidates[0].WorkingLabel = "different"
			case "checkpoint":
				later.CheckpointSHA256 = pilot.Digest([]byte("different checkpoint"))
				later.Resume = fmt.Sprintf("%s:%d:%s", later.Application, later.Completed, later.CheckpointSHA256)
			case "reservation":
				later.Spend.PolicyReservation.Work--
			case "config":
				later.ConfigSHA256 = pilot.Digest([]byte("different config"))
			case "status":
				later.Status = "PAUSED_BUDGET"
				later.Failure = &Failure{Phase: "HOST_SEMANTIC_EXCHANGE", Class: later.Status, Resource: "target", ExactOriginalError: "UNKNOWN"}
				later.FirstFailure = later.Failure
			}
			if !validReportValues(later, c) {
				t.Fatal("mutation failed value admission before history join")
			}
			err = s.deliver(&later)
			s.close()
			if err != nil {
				t.Fatal(err)
			}
			got, err := DeliverEarlyFailure(c, "ACQUISITION", "REFUSED")
			if err != nil {
				t.Fatal(err)
			}
			want := first
			if mode == "valid" {
				want = later
			}
			a := got.Admission
			if a == nil || a.PriorMachinePaths != want.MachinePaths || a.PriorHumanPaths != want.HumanPaths {
				t.Fatalf("wrong selected quartet: want edition %d, admission %+v", want.ReportRevision, a)
			}
			wantValidation := "UNKNOWN"
			if mode == "valid" {
				wantValidation = "LOCAL_CONSISTENCY_ONLY"
			}
			if a.PriorPublicationValidation != wantValidation {
				t.Fatalf("PriorPublicationValidation = %q, want %q", a.PriorPublicationValidation, wantValidation)
			}
			if got.Status != "FAILED" || got.Accepted || got.Authority != 0 || a.Coverage != "PREVIOUS_REPORT_OBSERVATION" || a.Counts != "PREVIOUS_REPORT_OBSERVATION" || a.LedgerObservation != "PREVIOUS_REPORT_OBSERVATION_NOT_RECOMPUTED" || a.CurrentValidation != "FAILED" || a.SourceValidation != "UNKNOWN" || a.LedgerValidation != "UNKNOWN" || a.UnadmittedPublications != (mode != "valid") || !reflect.DeepEqual(got.Spend, first.Spend) || !reflect.DeepEqual(got.Candidates, first.Candidates) || got.CheckpointSHA256 != first.CheckpointSHA256 || got.LedgerTip != first.LedgerTip || got.LedgerGeneration != first.LedgerGeneration {
				t.Fatal("delivery lost qualified prior observation")
			}
			for i, r := range []Report{first, later, got} {
				mp, hp := reportPaths(1 + 2*i)
				if r.MachinePaths != mp || r.HumanPaths != hp {
					t.Fatal("wrong edition paths", i)
				}
				for j, path := range []string{mp[0], mp[1], hp[0], hp[1]} {
					expected := mustJSON(r)
					if j >= 2 {
						expected = human(r)
					}
					raw, e := os.ReadFile(filepath.Join(c.Store, path))
					if e != nil || !bytes.Equal(raw, expected) {
						t.Fatalf("changed edition %d path %s: %v", i, path, e)
					}
				}
			}
		})
	}
}
