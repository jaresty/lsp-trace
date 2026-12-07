package scopejob

import "testing"

func TestOrderedPageFunding(t *testing.T) {
	const total = 28 << 20
	p, c, ok := ReserveOrderedFolderPage(total - 1)
	if ok || p != 0 || c != 0 {
		t.Fatal("partial page grant")
	}
	p, c, ok = ReserveOrderedFolderPage(total)
	orig := FolderBatchObligations()
	np, nv, ns, okNative := ReserveNativeRunPage(total)
	if !okNative || np < 32*16384 || np+nv+ns != orig.ProgressHead || nv != c || ns != 1<<20 || np != 1<<20-1 {
		t.Fatal("native sort not carved out before effects", np, nv, ns)
	}
	if a, b, c, ok := ReserveNativeRunPage(total - 1); ok || a+b+c != 0 {
		t.Fatal("native partial grant")
	}
	if !ok || c != 2<<20 || p != 2<<20-1 || p+c != orig.ProgressHead || p < 32*16384 || orig.Total() != total || orig.IntegrityRead != 4<<20 {
		t.Fatal("changed obligations", p, c, orig)
	}
}
