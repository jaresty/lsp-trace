package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"lsp-trace/census"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/sourceposition"
)

const censusSourceUsage = "usage: lsp-trace census source DIRECTORY --path src/file.go --start 0:0 --end 3:0 --encoding utf-16"

func captureCoordinate(raw string) (sourceposition.Position, error) {
	var p sourceposition.Position
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return p, errors.New("source: coordinate must be line:character")
	}
	values := [2]uint32{}
	for i, s := range parts {
		if s == "" {
			return p, errors.New("source: empty coordinate")
		}
		for _, c := range s {
			if c < '0' || c > '9' {
				return p, errors.New("source: unsigned decimal coordinates required")
			}
		}
		n, e := strconv.ParseUint(s, 10, 32)
		if e != nil {
			return p, e
		}
		values[i] = uint32(n)
	}
	return sourceposition.Position{Line: values[0], Character: values[1]}, nil
}
func parseCaptureSourceArgs(args []string) (string, census.CaptureSourceRequest, error) {
	var req census.CaptureSourceRequest
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return "", req, errors.New(censusSourceUsage)
	}
	values := map[string]string{}
	for i := 1; i < len(args); i++ {
		key, val, eq := strings.Cut(args[i], "=")
		switch key {
		case "--path", "--start", "--end", "--encoding":
		default:
			return "", req, errors.New("source: unsupported argument " + key)
		}
		if _, ok := values[key]; ok {
			return "", req, errors.New("source: duplicate " + key)
		}
		if !eq {
			if i+1 == len(args) {
				return "", req, errors.New("source: missing " + key)
			}
			i++
			val = args[i]
		}
		if val == "" {
			return "", req, errors.New("source: empty " + key)
		}
		values[key] = val
	}
	if len(values) != 4 {
		return "", req, errors.New("source: path, start, end and encoding are required")
	}
	req.Path = values["--path"]
	req.Encoding = values["--encoding"]
	if !fileuri.RetainedRelativePath(req.Path) || !sourceposition.Supported(req.Encoding) {
		return "", req, errors.New("source: noncanonical path or unsupported encoding")
	}
	var err error
	req.Range.Start, err = captureCoordinate(values["--start"])
	if err != nil {
		return "", req, err
	}
	req.Range.End, err = captureCoordinate(values["--end"])
	return args[0], req, err
}
func runCaptureSource(ctx context.Context, args []string, out, stderr io.Writer) (code int) {
	directory, req, err := parseCaptureSourceArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	deps, close, err := captureOfflineDependencies()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer func() {
		if e := close(); e != nil {
			fmt.Fprintln(stderr, e)
			code = 1
		}
	}()
	result, err := census.ReadCaptureSource(ctx, filepath.Join(directory, "capture.json"), deps, req)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err = encoder.Encode(result); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
