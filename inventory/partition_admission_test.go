package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	sg "lsp-trace/internal/structuralgrouping"
	"os"
	"path/filepath"
	"testing"
)

// A numerically coherent alternative still must match the actual retained input.
func TestCompactCoherentInputCorrespondence(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	o, _, view := startGroupFixture(t, b, deps, nil)
	if view.Status != "ready" {
		t.Fatal(view.Failure)
	}
	s := clone(o.state)
	var d sg.Document
	if err := json.Unmarshal(s.Partition.Structure, &d); err != nil {
		t.Fatal(err)
	}
	d.Input.Nodes[0].Node.Name = "changed retained observation"
	computed, err := sg.Compute(context.Background(), d.Input, d.EvidenceKind, d.Evidence, d.Parameters)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(computed.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	s.Partition.Structure = computed.Bytes()
	s.Partition.Communities, err = preparedCommunities(d, s.Partition.Roots)
	if err != nil {
		t.Fatal(err)
	}
	if err = bindPartition(s.Partition, s.Batch.Reference); err != nil {
		t.Fatal(err)
	}
	if err = retainPartition(context.Background(), s.Partition, deps); err != nil {
		t.Fatal(err)
	}
	if err = validatePartition(context.Background(), s.Partition, s.Batch.Reference); err != nil {
		t.Fatal("coherent numerical control", err)
	}
	if _, err = o.referenceReaderFor(context.Background(), s); !errors.Is(err, ErrInvalid) {
		t.Fatal("coherent alternative replaced actual retained input", err)
	}
}

// Reproduce the independent review's complete, rehashed replacement rather than
// testing only dangling membership IDs. This is logical result correspondence,
// not a claim about cryptographic or hostile-filesystem protections.
func TestGroupedPartitionAdmission(t *testing.T) {
	b, deps, _ := sourceBatch(t)
	owner, run, view := startGroupFixture(t, b, deps, nil)
	if view.Status != "ready" || len(view.Index) != 4 {
		t.Fatal("control not four actual communities")
	}
	writeSnapshot := func(s snapshot) string {
		t.Helper()
		if err := retainPartition(context.Background(), s.Partition, deps); err != nil {
			t.Fatal(err)
		}
		s = persistedSnapshot(s)
		body, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(envelope{Digest: digest(body), State: s})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "inventory.json")
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	mutations := []struct {
		name   string
		change func(*sg.Document)
	}{
		{"rehashed-replacement", func(d *sg.Document) {
			all := []string{}
			for _, n := range d.Input.Nodes {
				all = append(all, n.ID)
			}
			d.Math.Partition.Communities = d.Math.Partition.Communities[:1]
			d.Math.Partition.Communities[0].Members = all
		}},
		{"parameter", func(d *sg.Document) { d.Parameters.Seed++ }},
		{"input", func(d *sg.Document) { d.Input.Nodes[0].Node.Name = "changed" }},
		{"graph-weight", func(d *sg.Document) { d.Math.Graph[0].Weight++ }},
		{"pair-weight", func(d *sg.Document) { d.Math.Pairs[0].Numerator = "999" }},
		{"graph-endpoint", func(d *sg.Document) { d.Math.Graph[0].To = d.Math.Graph[0].From }},
		{"algorithm", func(d *sg.Document) { d.Math.Partition.Algorithm = "OTHER" }},
		{"partition-seed", func(d *sg.Document) { d.Math.Partition.Seed++ }},
		{"partition-resolution", func(d *sg.Document) { d.Math.Partition.Resolution++ }},
		{"logical-result", func(d *sg.Document) { d.Math.Partition.LogicalDigest = digest([]byte("different logical result")) }},
		{"outcome", func(d *sg.Document) { d.Math.Partition.Outcome = "OTHER" }},
		{"boundary", func(d *sg.Document) { d.BoundaryStatus = "COMPUTED" }},
		{"coherent-pair-and-graph", func(d *sg.Document) { d.Math.Graph[0].Weight = 999; d.Math.Pairs[0].Numerator = "999" }},
	}
	if _, err := fixtureAssignment(t, owner, run, view.Index[0].Task.ID, "controlled-author"); err != nil {
		t.Fatal(err)
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			s := clone(owner.state)
			var d sg.Document
			if err := json.Unmarshal(s.Partition.Structure, &d); err != nil {
				t.Fatal(err)
			}
			mutation.change(&d)
			s.Partition.Structure = mustStructureBytes(d)
			var err error
			s.Partition.Communities, err = preparedCommunities(d, s.Partition.Roots)
			if err != nil {
				t.Fatal(err)
			}
			if err = bindPartition(s.Partition, s.Batch.Reference); err != nil {
				t.Fatal(err)
			}
			// Bind the fixture fence to the mutated task so submission reaches
			// numerical admission rather than failing earlier at fence lookup.
			s.Assignments[0].Task = initial(s)[0].Task
			path := writeSnapshot(s)
			before, _ := json.Marshal(s)
			if _, err = ReopenReferenceContext(context.Background(), path, deps); !errors.Is(err, ErrInvalid) {
				t.Errorf("rehashed numerical result admitted at reopen: %v", err)
			}
			// Independently exercise operation admission, without relying on reopen refusal.
			corrupted := &Owner{path: path, state: s, references: &deps}
			if _, err = corrupted.ReadContext(context.Background(), run, Selection{Structure: true}); !errors.Is(err, ErrInvalid) {
				t.Errorf("rehashed numerical result admitted by Structure: %v", err)
			}
			task := initial(s)[0].Task
			if _, err = fixtureSubmit(t, corrupted, context.Background(), run, task.ID, task.Revision, Answer{Actor: "controlled-author", Description: controlledDescription}); !errors.Is(err, ErrInvalid) {
				t.Errorf("rehashed numerical result admitted by Submit: %v", err)
			}
			after, _ := json.Marshal(corrupted.state)
			if !bytes.Equal(before, after) {
				t.Error("refusal changed snapshot")
			}
		})
	}
	t.Run("valid-stored-bytes", func(t *testing.T) {
		path := writeSnapshot(owner.state)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		reopened, err := ReopenReferenceContext(context.Background(), path, deps)
		if err != nil {
			t.Fatal(err)
		}
		v, err := reopened.ReadContext(context.Background(), run, Selection{Structure: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(v.Structure.Proposal) != 0 || v.ReferenceEvidence != nil || v.Structure.Partition != digest(owner.state.Partition.Structure) || !bytes.Equal(reopened.state.Partition.Structure, owner.state.Partition.Structure) {
			t.Fatalf("implicit full evidence or verification replaced stored result: Proposal=%q ReferenceEvidence=%t PartitionMatch=%t StoredBytesMatch=%t", v.Structure.Proposal, v.ReferenceEvidence != nil, v.Structure.Partition == digest(owner.state.Partition.Structure), bytes.Equal(reopened.state.Partition.Structure, owner.state.Partition.Structure))
		}
		after, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("verification rewrote snapshot", err)
		}
		task := view.Index[0].Task
		if _, err = fixtureSubmit(t, reopened, context.Background(), run, task.ID, task.Revision, Answer{Actor: "controlled-author", Description: controlledDescription}); err != nil {
			t.Fatal(err)
		}
	})
}
