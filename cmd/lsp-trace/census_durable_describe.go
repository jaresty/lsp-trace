//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	sc "lsp-trace/internal/inventorysuccessor/sourcecontinuation"
	"lsp-trace/internal/publication"
)

// Store is local application configuration, never a path from a task/answer.
// Require an existing private directory; setup/provisioning is explicit.
func openCensusDurableStore() (*publication.Root, error) {
	p := os.Getenv(censusDurableStoreEnv)
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return nil, errors.New("LSP_TRACE_CENSUS_STORE must configure an existing absolute private application directory")
	}
	r, e := publication.OpenRoot(p)
	if e != nil {
		return nil, e
	}
	if e = r.ValidatePrivate(); e != nil {
		return nil, errors.Join(e, r.Close())
	}
	return r, nil
}

// Host-neutral request protocol: no host process, Python, Node, Pi or provider.
// Submission is read from stdin, other arguments are IDs and bounded integers.
func runCensusDurableDescribe(args []string, input io.Reader, out, diagnostic io.Writer) int {
	fail := func(e error) int { fmt.Fprintln(diagnostic, e); return 1 }
	if len(args) < 3 {
		return fail(errors.New("usage: census durable task|read|submit|result RUN_ID TASK_ID [ARTIFACT OFFSET LIMIT | ROLE]"))
	}
	root, e := openCensusDurableStore()
	if e != nil {
		return fail(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store := sc.DurableDescribeStoreV1{Root: root}
	var result any
	run, task := args[1], args[2]
	switch args[0] {
	case "task":
		if len(args) != 3 {
			e = sc.ErrDurableDescribeV1
			break
		}
		result, e = store.Task(ctx, run, task)
	case "read":
		if len(args) != 6 {
			e = sc.ErrDurableDescribeV1
			break
		}
		offset, oe := strconv.Atoi(args[4])
		limit, le := strconv.Atoi(args[5])
		if oe != nil || le != nil {
			e = sc.ErrDurableDescribeV1
			break
		}
		result, e = store.Read(ctx, run, task, args[3], offset, limit)
	case "submit":
		if len(args) != 4 {
			e = sc.ErrDurableDescribeV1
			break
		}
		// Transport failure does not submit a partial answer. Complete oversized or
		// malformed answers still reach Submit and spend its persistent claim.
		var pending sc.DurableDescribeTaskV1
		pending, e = store.Task(ctx, run, task)
		if e != nil || pending.Status != "PENDING" || args[3] != "interpreter" {
			e = sc.ErrDurableDescribeV1
			break
		}
		var stop context.CancelFunc
		ctx, stop = context.WithDeadline(ctx, time.Unix(0, pending.DeadlineUnixNano))
		defer stop()
		var raw []byte
		raw, e = readCensusDurableInput(ctx, input)
		if e == nil {
			e = store.Submit(ctx, run, task, args[3], raw)
		}
		if e == nil {
			result, e = store.Task(ctx, run, task)
		}
	case "result":
		if len(args) != 3 {
			e = sc.ErrDurableDescribeV1
			break
		}
		var raw []byte
		raw, e = store.Result(ctx, run, task)
		if e == nil {
			result = struct {
				Schema, Status string
				Authority      uint8
				Accepted       bool
				Completeness   string
				Description    json.RawMessage
			}{"lsp-trace.durable-describe-result.v1", "DESCRIBED_NOT_REVIEWED", 0, false, "UNKNOWN", raw}
		}
	default:
		e = sc.ErrDurableDescribeV1
	}
	e = errors.Join(e, root.Close())
	if e != nil {
		return fail(e)
	}
	if e = json.NewEncoder(out).Encode(result); e != nil {
		return fail(e)
	}
	return 0
}
