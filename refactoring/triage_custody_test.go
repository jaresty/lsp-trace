package refactoring

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPairTriageFreshEvidence(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	job, e := StartTriage(ctx, source, dir, []int{0})
	if e != nil {
		t.Fatal(e)
	}
	work, e := job.Claim(ctx, "a", "one")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = job.Read(ctx, work.Assignment.Task.ID, "", 1); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, triagePrefix+job.state.Report.ID+".json")
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	// Valid JSON with identical parsed content but different original bytes/length.
	raw = append(raw, ' ')
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = job.Read(ctx, work.Assignment.Task.ID, "", 1); e == nil {
		t.Fatal("changed original custody accepted")
	}
}
