package applicationinventory

import "testing"

func TestNativePrepPageShortfall(t *testing.T) {
	q, ok := prepPageGrant(500, 900, 48<<10, 1<<30)
	if !ok {
		t.Fatal()
	}
	if _, ok = prepPageGrant(500, 900, 48<<10, q-1); ok {
		t.Fatal("underfunded page")
	}
	if got, ok := prepPageGrant(500, 900, 48<<10, q); !ok || got != q {
		t.Fatal("exact funding refused")
	}
	for _, n := range []int{0, 256<<10 + 1} {
		if _, ok = prepPageGrant(500, n, 48<<10, 1<<30); ok {
			t.Fatal("unbounded page")
		}
	}
}
