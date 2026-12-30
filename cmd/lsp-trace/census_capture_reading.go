package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"lsp-trace/census"
)

const censusReadingUsage = "usage: lsp-trace census reading DIRECTORY (--source PATH --start L:C --end L:C --encoding utf-8|utf-16|utf-32 | --symbol TOKEN | --relationship-source TOKEN | --evidence | --after TOKEN) [--size N]"

func parseCaptureReadingArgs(args []string) (string, census.CaptureReadingRequest, error) {
	var req census.CaptureReadingRequest
	bad := func(message string) (string, census.CaptureReadingRequest, error) {
		return "", req, errors.New("reading: " + message)
	}
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return bad(censusReadingUsage)
	}
	values := map[string]string{}
	for i := 1; i < len(args); i++ {
		key, val, eq := strings.Cut(args[i], "=")
		switch key {
		case "--source", "--start", "--end", "--encoding", "--evidence", "--symbol", "--relationship-source", "--after", "--size":
		default:
			return bad("unsupported argument " + key)
		}
		if _, ok := values[key]; ok {
			return bad("duplicate " + key)
		}
		if key == "--evidence" {
			if eq {
				return bad("--evidence takes no value")
			}
			values[key] = "true"
			continue
		}
		if !eq {
			if i+1 == len(args) {
				return bad("missing " + key)
			}
			i++
			val = args[i]
		}
		if val == "" || strings.HasPrefix(val, "--") {
			return bad("missing or empty " + key)
		}
		values[key] = val
	}
	req.After = values["--after"]
	if size, ok := values["--size"]; ok {
		for _, c := range size {
			if c < '0' || c > '9' {
				return bad("positive decimal size required")
			}
		}
		n, err := strconv.Atoi(size)
		if err != nil || n < 1 {
			return bad("positive size in range required")
		}
		req.Size = n
	}
	sourceFlags := 0
	for _, key := range []string{"--source", "--start", "--end", "--encoding"} {
		if _, ok := values[key]; ok {
			sourceFlags++
		}
	}
	if values["--relationship-source"] != "" {
		if sourceFlags != 0 || values["--symbol"] != "" || values["--evidence"] != "" || req.After != "" {
			return bad("mixed relationship selectors")
		}
		req.Selection = &census.CaptureReadingSelection{Mode: "relationship", Relationship: values["--relationship-source"]}
	} else if values["--symbol"] != "" {
		if sourceFlags != 0 || values["--evidence"] != "" || req.After != "" {
			return bad("mixed symbol selectors")
		}
		req.Selection = &census.CaptureReadingSelection{Mode: "symbol", Symbol: values["--symbol"]}
	} else if values["--evidence"] != "" {
		if sourceFlags != 0 {
			return bad("mixed evidence and source selectors")
		}
		req.Selection = &census.CaptureReadingSelection{Mode: "evidence"}
	} else if sourceFlags != 0 {
		if sourceFlags != 4 {
			return bad("complete source selectors required")
		}
		_, source, err := parseCaptureSourceArgs([]string{args[0], "--path", values["--source"], "--start", values["--start"], "--end", values["--end"], "--encoding", values["--encoding"]})
		if err != nil {
			return "", req, err
		}
		req.Selection = &census.CaptureReadingSelection{Mode: "source", Source: &source}
	} else if req.After == "" {
		return bad("selection or cursor required")
	}
	return args[0], req, nil
}

func runCaptureReading(ctx context.Context, args []string, out, stderr io.Writer) int {
	directory, request, err := parseCaptureReadingArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	deps, close, err := captureOfflineDependencies()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	page, err := census.ReadCaptureReading(ctx, filepath.Join(directory, "capture.json"), deps, request)
	// Close before emitting: a close/validation failure must not emit a success page.
	if err = finishCaptureOffline(out, close, page, err); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
