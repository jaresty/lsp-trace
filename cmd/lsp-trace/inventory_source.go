package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/discoveryfilter"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/server"
	inv "lsp-trace/inventory"
)

// Canonical census uses the existing ordinary source owner and explicit provider configuration.
// There is no installer, background service, batch cursor or automatic replay.
type inventorySourceConfig struct {
	Workspace          string
	Roots              []string
	PrunedDirectories  []string `json:",omitempty"`
	Filters            censusacquisition.Filters
	DownDepth, UpDepth int
	Command            string
	Args, Env          []string
}

func (c *inventorySourceConfig) validate() error {
	if c.Workspace == "" || len(c.Roots) == 0 || c.Command == "" || c.DownDepth < 0 || c.UpDepth < 0 {
		return inv.ErrInvalid
	}
	for _, root := range c.Roots {
		if strings.TrimSpace(root) == "" {
			return inv.ErrInvalid
		}
	}
	if err := discoveryfilter.ValidatePatterns(c.Filters.Includes, c.Filters.Excludes); err != nil {
		return err
	}
	workspace, err := filepath.Abs(c.Workspace)
	if err != nil {
		return err
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return err
	}
	c.Workspace = workspace
	return nil
}
func inventorySourceAcquire(ctx context.Context, c inventorySourceConfig, references ...inv.ReferenceDependencies) (b inv.Batch, err error) {
	if len(references) > 1 {
		return b, inv.ErrInvalid
	}
	active, cancel := context.WithCancel(ctx)
	defer cancel()
	proc, err := server.Start(active, c.Command, c.Args, c.Env)
	if err != nil {
		return b, err
	}
	// Process cancellation unblocks writes as well as reads. Always reap before
	// returning to the owner and releasing the CLI's mutation admission.
	conn := jsonrpc.NewWithTrace(proc.Stdout, proc.Stdin, nil)
	defer func() { cancel(); _ = stopServerTransport(proc, conn, 0) }()
	client := lsp.NewClient(conn)
	if err = client.Initialize(active, fileuri.FromPath(c.Workspace)); err != nil {
		return b, err
	}
	scope := provider.Scope{Workspace: c.Workspace, Roots: c.Roots, Filters: c.Filters, PrunedDirectories: c.PrunedDirectories, DownDepth: c.DownDepth, UpDepth: c.UpDepth,
		Context: acquisition.AcquisitionContext{ID: "inventory-source", SessionID: "ordinary-provider", Generation: 1, PositionEncoding: "utf-16"}}
	evidence, acquireErr := provider.Acquire(active, client, scope)
	record, recordErr := evidence.Record()
	if recordErr == nil {
		if len(references) == 1 {
			var raw []byte
			raw, err = json.Marshal(record)
			if err == nil {
				b, err = inv.ReferenceBatch(context.WithoutCancel(active), raw, references[0])
			}
		} else {
			b, err = inv.SourceBatch(active, record)
		}
	}
	if active.Err() == nil {
		err = errors.Join(err, client.Shutdown(active))
	}
	return b, errors.Join(acquireErr, recordErr, err)
}
