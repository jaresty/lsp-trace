package sessionruntime

import (
	"context"
	"testing"
)

func TestFolderCandidateObservation(t *testing.T) {
	newSession := func() *PrivateDiscoverySession {
		w := &privateDiscoveryWindow{ctx: context.Background(), remaining: PrivateDiscoveryLimits{Work: 10000, RetainedBytes: 10000}}
		s := &PrivateDiscoverySession{client: privateDiscoveryClient{w: w}, members: []PrivateDiscoveryMember{{Path: "x", URI: "file:///x"}}, supplied: map[string]bool{"file:///x": true}}
		s.digests[0][0] = 17
		s.digestAvailable[0] = true
		return s
	}
	s := newSession()
	if _, _, ok := s.candidates.Read(); ok {
		t.Fatal("legacy observation must be unknown")
	}
	rows := []FolderCandidate{{Path: "x", URI: "file:///x", Outcome: "QUERIED_NOT_CONFIRMED", Reason: "NO_ITEM"}, {Ordinal: 1, Path: "x", URI: "file:///x", Outcome: "NOT_QUERIED", Reason: "CANDIDATE_LIMIT"}}
	if err := s.StageFolderCandidates(rows, true); err != nil {
		t.Fatal(err)
	}
	rows[0].Reason = "changed"
	obs := s.candidates
	got, partial, ok := obs.Read()
	if !partial || !ok || len(got) != 2 || got[0].Reason != "NO_ITEM" || got[1].Outcome != "NOT_QUERIED" || got[0].SourceDigest[0] != 17 {
		t.Fatalf("observation: %+v", got)
	}
	got[0].Reason = "changed"
	got, _, _ = obs.Read()
	if got[0].Reason != "NO_ITEM" {
		t.Fatal("mutable observation")
	}
	if s.StageFolderCandidates(nil, false) == nil {
		t.Fatal("restaging allowed")
	}
	s = newSession()
	s.closed = true
	if s.StageFolderCandidates(nil, false) == nil {
		t.Fatal("staged after close")
	}
	s = newSession()
	if err := s.StageFolderCandidates(nil, false); err != nil {
		t.Fatal(err)
	}
	if r, p, o := s.candidates.Read(); len(r) != 0 || p || !o {
		t.Fatal("observed empty lost")
	}
	s = newSession()
	s.digestAvailable[0] = false
	if s.StageFolderCandidates(rows, false) == nil {
		t.Fatal("accepted unstaged source")
	}
}
