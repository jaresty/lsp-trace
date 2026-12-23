package presentation

import (
	"context"
	"lsp-trace/internal/graph"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/retainedprojectiontestfixture"
	"os"
	"strings"
	"testing"
)

func TestTraceNativeAdmittedTreeAndHostBoundary(t *testing.T) {
	path := t.TempDir()
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := publication.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	raw := retainedprojectiontestfixture.TraceNativeFixture(t, root, false, false)
	tree, err := RenderTraceNative(context.Background(), root, raw, TraceV5Options{})
	if err != nil || !strings.Contains(tree, "TARGET F") || !strings.Contains(tree, "direct outgoing: OBSERVED_EMPTY (retained edges: 0)") || !strings.Contains(tree, "presentation only") {
		t.Fatalf("native tree=%q err=%v", tree, err)
	}
	budgetRaw := retainedprojectiontestfixture.TraceNativeFixture(t, root, false, true)
	budgetTree, err := RenderTraceNative(context.Background(), root, budgetRaw, TraceV5Options{})
	if err != nil || !strings.Contains(budgetTree, "status: PARTIAL") {
		t.Fatalf("native budget status: %q %v", budgetTree, err)
	}
	for _, failed := range []bool{false, true} {
		siblingRaw := retainedprojectiontestfixture.TraceNativeSiblingFixture(t, root, failed)
		g, err := AdmitTraceNativeGraph(context.Background(), root, siblingRaw)
		if err != nil {
			t.Fatal(err)
		}
		want := graph.TopmostSiblingNoExactRelations
		if failed {
			want = graph.Unknown
		}
		if !g.Invocation.Expansion.TopmostSiblings || g.Invocation.Expansion.TopmostSiblingOutcome != want {
			t.Fatalf("sibling observation failed=%v: %+v", failed, g.Invocation.Expansion)
		}
	}
	wrong, err := publication.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer wrong.Close()
	if _, err := RenderTraceNative(context.Background(), wrong, raw, TraceV5Options{}); err == nil {
		t.Fatal("unbound root admitted")
	}
	if _, err := RenderTraceNative(context.Background(), root, []byte(`{"schema_version":"lsp-trace.graph-provenance.v5"}`), TraceV5Options{}); err == nil {
		t.Fatal("legacy carrier accepted as native")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := RenderTraceNative(ctx, root, raw, TraceV5Options{}); err == nil {
		t.Fatal("canceled native render succeeded")
	}
}
