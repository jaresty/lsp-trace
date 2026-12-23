package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestNativeReplayCompactProtocolOwnerSeparate(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	client := &controlledNativeSupply{fakeClient: f, versions: []int64{1}, body: "SOURCE_NOT_PROTOCOL"}
	original, _ := json.Marshal(f.symbols[a.URI])
	calls := 0
	owner := func(rec RequestRecord, predecessor string, s Supply, _ int) ([]byte, error) {
		calls++
		if predecessor == "" || s.URI != a.URI || len(s.Observation) == 0 || string(rec.Response) != `"controlled-token"` {
			return nil, errors.New("controlled original ownership mismatch")
		}
		return original, nil
	}
	ctx := WithSymbolOriginal(context.Background(), owner)
	f.hook = func(ctx context.Context, key string) error {
		if key == "symbols:"+a.URI {
			offer := ScheduledSymbolOffer(ctx)
			if offer == nil {
				return errors.New("missing symbol offer")
			}
			offer.Token = "controlled-token"
		}
		return nil
	}
	q := request(a)
	q.Root.Locator = Locator{URI: a.URI, Symbol: a.Name}
	q.frozenFolderOwner = true
	runner := newRunner(ctx, client, q)
	runner.result.Policy = MixedRelationPolicy
	runner.definitionProbe = emptyCountProbe
	if err := runner.runSchedule(); err != nil {
		t.Fatal(err)
	}
	if err := ValidateResultWithSymbolOwner(runner.result, owner); err != nil {
		t.Fatal(err)
	}
	in := replayInputOf(runner.result)
	if _, err := AdmitNativeReplay(in, controlledMetadata); err == nil {
		t.Fatal("missing protocol original owner accepted")
	}
	n, err := AdmitNativeReplayWithSymbolOwner(in, controlledMetadata, owner)
	if err != nil {
		t.Fatal(err)
	}
	if len(n.protocols) != 1 {
		t.Fatal("original protocol payload not retained separately")
	}
	before := calls
	nativeEquivalent(t, runner.result, n)
	if calls != before {
		t.Fatal("semantic replay called original owner or source fallback")
	}
}
