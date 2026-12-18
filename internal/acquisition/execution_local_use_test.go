package acquisition

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

type localUseBoundary struct {
	*controlledBoundary
	uses   []LocalOperationUse
	reject bool
}

func (o *localUseBoundary) RecordLocalUse(ctx context.Context, u LocalOperationUse) (OperationBinding, error) {
	if err := ctx.Err(); err != nil {
		return OperationBinding{}, err
	}
	r, ok := o.slots[u.ExecutionID]
	if !ok || r == nil {
		return OperationBinding{}, errors.New("unknown local execution")
	}
	o.uses = append(o.uses, u)
	disposition := OperationReused
	if o.reject {
		disposition = OperationRefused
	}
	return OperationBinding{ExecutionID: u.ExecutionID, UseID: fmt.Sprintf("local-%d", len(o.uses)), Disposition: disposition}, nil
}
func localUseRequest() Request {
	r := controlledRequest()
	alias := r.Root
	alias.ID = "root-alias"
	r.RequiredTargets = append(r.RequiredTargets, alias)
	return r
}
func TestExecutionBoundaryLocalUse(t *testing.T) {
	baseline := newControlledBoundary()
	want, err := AcquireMixedWithBoundary(context.Background(), localUseRequest(), baseline)
	if err != nil {
		t.Fatal(err)
	}
	owner := &localUseBoundary{controlledBoundary: newControlledBoundary()}
	got, err := AcquireMixedWithBoundary(context.Background(), localUseRequest(), owner)
	if err != nil {
		t.Fatal(err)
	}
	if got.Usage != want.Usage || owner.attempts != baseline.attempts || len(got.Operations) != len(want.Operations) {
		t.Errorf("ASSERT_LOCAL_USE_NO_ATTEMPT: got=%+v want=%+v", got.Usage, want.Usage)
	} else {
		t.Log("ASSERT_LOCAL_USE_NO_ATTEMPT: pass")
	}
	kinds := map[string]bool{}
	for _, event := range got.LocalUses {
		if event.Use.TargetID == "root-alias" {
			kinds[event.Use.Kind] = true
		}
		if event.Binding.ExecutionID != event.Use.ExecutionID || event.Binding.UseID == "" || event.Binding.Disposition != OperationReused {
			t.Fatal("invalid local binding")
		}
	}
	if !kinds["resolution"] || !kinds["query"] {
		t.Fatalf("ASSERT_LOCAL_USE_ATTRIBUTION: kinds=%v", kinds)
	}
	t.Log("ASSERT_LOCAL_USE_ATTRIBUTION: pass")
}
func TestExecutionBoundaryLocalUseRefusal(t *testing.T) {
	owner := &localUseBoundary{controlledBoundary: newControlledBoundary(), reject: true}
	_, err := AcquireMixedWithBoundary(context.Background(), localUseRequest(), owner)
	if err == nil {
		t.Fatal("ASSERT_LOCAL_USE_REFUSAL: refused local projection accepted")
	}
	t.Log("ASSERT_LOCAL_USE_REFUSAL: pass")
}
