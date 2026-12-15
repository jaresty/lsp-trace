package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func TestDriveFolderRanges(t *testing.T) {
	for _, mode := range []string{"complete", "cancel", "uncertain", "unchanged"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var seen []string
			var diag bytes.Buffer
			code := driveFolderRanges(ctx, "run", "h1", &diag, func(h string, next *string) int {
				seen = append(seen, h)
				if len(seen) > 3 {
					t.Fatal("replayed checkpoint")
				}
				switch h {
				case "h1":
					*next = "h2"
					switch mode {
					case "cancel":
						cancel()
					case "uncertain":
						return 1
					case "unchanged":
						*next = h
					}
				case "h2":
					*next = "h3"
				}
				return 0
			})
			if mode == "complete" {
				if code != 0 || !slices.Equal(seen, []string{"h1", "h2", "h3"}) {
					t.Fatal(code, seen)
				}
				return
			}
			if code == 0 || !slices.Equal(seen, []string{"h1"}) {
				t.Fatal(code, seen)
			}
			if mode == "cancel" {
				var d map[string]string
				if json.Unmarshal(diag.Bytes(), &d) != nil || d["Head"] != "h2" || d["Status"] != "STOPPED_BEFORE_NEXT_CLAIM" {
					t.Fatal(diag.String())
				}
			}
		})
	}
}
