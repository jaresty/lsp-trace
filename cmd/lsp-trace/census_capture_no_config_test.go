package main

import "testing"

func TestCaptureNoAnalysisInput(t *testing.T) {
	for _, flag := range []string{"--analysis-input", "--analysis-input=arbitrary.settings"} {
		t.Run(flag, func(t *testing.T) {
			_, _, _, e := parseCaptureArgs([]string{"scope", "directory", flag})
			if e == nil {
				t.Fatal("P3.no-analysis-input: removed configuration option accepted")
			}
		})
	}
}
