package main

import (
	"testing"
	"time"

	"lsp-trace/internal/censusrequest"
)

func TestCensusLegacyTimeoutDefaultsUnchanged(t *testing.T) {
	if censusrequest.DefaultTimeoutMS != 60000 {
		t.Fatal("shared receipt default changed")
	}
	for _, args := range [][]string{
		{"--workspace", "/workspace", "--server", "gopls", "--publication-root", "/private"},
	} {
		o, err := parseCensusCLIOptions(args)
		if err != nil {
			t.Fatal(err)
		}
		if o.Timeout != 60*time.Second {
			t.Fatalf("legacy timeout = %s", o.Timeout)
		}
	}
}
