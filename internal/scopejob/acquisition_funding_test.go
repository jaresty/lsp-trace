package scopejob

import "testing"

func TestAcquisitionBalance(t *testing.T) {
	unlimited, limit := uint64(0), uint64(100)
	const ceiling = ^uint64(0) / 32
	for _, tc := range []struct {
		name                          string
		life                          *uint64
		aggregate, acq, paid, request uint64
		want                          bool
	}{
		{"fresh above former cap", &unlimited, 300, 250, 0, 64, true}, {"op one short", &unlimited, 300, 250, 0, 65, false}, {"one operation two claims exact", &unlimited, 300, 250, 20, 44, true}, {"two claims cannot split", &unlimited, 300, 250, 20, 45, false}, {"lifetime exact", &limit, 120, 90, 0, 10, true}, {"lifetime one short", &limit, 120, 91, 0, 10, false}, {"ambiguous paid", &limit, 12, 2, 3, 1, false}, {"invalid aggregate", &unlimited, 12, 13, 0, 1, false}, {"lifetime corrupt", &limit, 200, 101, 0, 1, false}, {"legacy cumulative", nil, 80, 62, 0, 3, false}, {"work multiplication exact", &unlimited, ceiling - 2, 100, 0, 2, true}, {"work multiplication overflow", &unlimited, ceiling - 2, 100, 0, 3, false}} {
		t.Run(tc.name, func(t *testing.T) {
			remain, ok := AcquisitionBalance(64, tc.life, tc.aggregate, tc.acq, tc.paid)
			if (ok && tc.request <= remain) != tc.want {
				t.Fatal(remain, ok)
			}
		})
	}
}
