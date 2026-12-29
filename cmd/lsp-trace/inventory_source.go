package main

import (
	"context"
	"errors"
	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/acquisition/provider"
	"lsp-trace/internal/censusacquisition"
	"lsp-trace/internal/discoveryfilter"
	"lsp-trace/internal/fileuri"
	"lsp-trace/internal/jsonrpc"
	"lsp-trace/internal/lsp"
	"lsp-trace/internal/scopejob"
	inv "lsp-trace/inventory"
	"path/filepath"
	"strings"
)

type inventorySourceConfig struct {
	LanguagePolicy     *scopejob.LanguagePolicy `json:",omitempty"`
	Workspace          string
	Roots              []string
	ExplorationRoots   []string `json:",omitempty"`
	PrunedDirectories  []string `json:",omitempty"`
	Filters            censusacquisition.Filters
	DownDepth, UpDepth int
	Command            string
	Args, Env          []string
}

// Same scope validation as baseline inventory_source.go.
func (c *inventorySourceConfig) validate() error {
	if c.LanguagePolicy != nil {
		if err := c.LanguagePolicy.Validate(); err != nil {
			return err
		}
	}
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
	return provider.ValidateExplorationPolicy(provider.Scope{Workspace: c.Workspace, Roots: c.Roots, ExplorationRoots: c.ExplorationRoots})
}

// Census callback: always attempt Record after Acquire, including acquire errors.
// Conditional provider shutdown and owned transport cleanup finish before return;
// census then retains valid diagnostics with WithoutCancel and binds the outcome.
func inventorySourceAcquire(ctx context.Context, c inventorySourceConfig) (record provider.Record, err error) {
	if err := c.validate(); err != nil {
		return record, err
	}
	err = withServerTransport(ctx, c.Command, c.Args, c.Env, func(active context.Context, conn *jsonrpc.Conn) error {
		client := lsp.NewClient(conn)
		if err := client.Initialize(active, fileuri.FromPath(c.Workspace)); err != nil {
			return err
		}
		scope := provider.Scope{LanguagePolicy: c.LanguagePolicy.Clone(), Workspace: c.Workspace, Roots: c.Roots, ExplorationRoots: c.ExplorationRoots, Filters: c.Filters, PrunedDirectories: c.PrunedDirectories, DownDepth: c.DownDepth, UpDepth: c.UpDepth,
			Context: acquisition.AcquisitionContext{ID: "inventory-source", SessionID: "ordinary-provider", Generation: 1, PositionEncoding: "utf-16"}}
		evidence, acquireErr := provider.Acquire(active, client, scope)
		var recordErr error
		record, recordErr = evidence.Record()
		var shutdownErr error
		if active.Err() == nil {
			shutdownErr = client.Shutdown(active)
		}
		return errors.Join(acquireErr, recordErr, shutdownErr)
	})
	return record, err
}
