//go:build darwin || linux

package main

import (
	"context"
	ai "lsp-trace/internal/applicationinventory"
	"strings"
	"time"
)

// One parser owns both dispatch and timeout policy, including leading options.
func censusDurableArguments(args []string) (positional []string, explicit, direct string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--machine" {
			continue
		}
		if arg == "--store" {
			if direct != "" || i+1 >= len(args) {
				return nil, "", "", ai.ErrDurableInventory
			}
			i++
			direct = args[i]
			if direct == "" {
				return nil, "", "", ai.ErrDurableInventory
			}
			continue
		}
		if arg == "--publication-root" || strings.HasPrefix(arg, "--publication-root=") {
			if explicit != "" {
				return nil, "", "", ai.ErrDurableInventory
			}
			if arg == "--publication-root" {
				i++
				if i >= len(args) {
					return nil, "", "", ai.ErrDurableInventory
				}
				explicit = args[i]
			} else {
				explicit = strings.TrimPrefix(arg, "--publication-root=")
			}
			if explicit == "" {
				return nil, "", "", ai.ErrDurableInventory
			}
		} else {
			positional = append(positional, arg)
		}
	}
	return
}
func censusDurableCommandContext(parent context.Context, args []string) (context.Context, context.CancelFunc) {
	positional, _, _, e := censusDurableArguments(args)
	if e == nil && len(positional) > 0 && (censusRecoveryOperation(positional[0]) || positional[0] == "result") {
		// Ordinary Result receives its existing timeout after bounded recovery dispatch.
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, 30*time.Second)
}
