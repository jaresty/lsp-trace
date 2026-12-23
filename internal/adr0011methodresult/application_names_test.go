package adr0011methodresult

import (
	"lsp-trace/internal/publication"
	"testing"
)

func applicationNames(t *testing.T, root *publication.Root) []string {
	t.Helper()
	var names []string
	if err := root.VisitApplicationNamesBounded(1024, func(name string) error { names = append(names, name); return nil }); err != nil {
		t.Fatal(err)
	}
	return names
}
