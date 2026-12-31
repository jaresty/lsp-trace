package refactoring

import (
	"context"
	"testing"
)

func TestTriageContributionRequiresIndependentReview(t *testing.T) {
	ctx := context.Background()
	source, dir := triageFixture(t)
	j, err := StartTriage(ctx, source, dir, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	author, err := j.Claim(ctx, "author", "author-1")
	if err != nil {
		t.Fatal(err)
	}
	a := *author.Example
	a.Contribution = []byte(`{"Disposition":"investigate-further","Rationale":"Controlled report-content investigation."}`)
	if _, err = j.Submit(ctx, a); err != nil {
		t.Fatal(err)
	}
	j, err = OpenTriage(dir)
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := j.Claim(ctx, "reviewer", "review-1")
	if err != nil {
		t.Fatal(err)
	}
	if reviewer.Disposition != "active" || reviewer.Assignment.Task.Kind != "pair-review" {
		t.Fatalf("contribution must produce independent review, got %s / %s", reviewer.Disposition, reviewer.Assignment.Task.Kind)
	}
}
