package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Deliberately limited to the two owned package directories. This is a guard
// against reintroducing named retired owners, not whole-program reachability.
func TestOrphanStorageOwnersRetired(t *testing.T) {
	for _, scope := range []struct {
		dir            string
		files, symbols []string
	}{
		{dir: ".", files: []string{"census_config_owner_unix.go", "census_config_owner_other.go"}, symbols: []string{"censusDefaultConfigDirectory", "censusOwnedDirectory", "censusConfigAncestorSafe"}},
		{dir: filepath.Join("..", "..", "internal", "publication"), files: []string{
			"reviewer_operation_lock.go", "reviewer_operation_lock_test.go", "boundfile_commit_capability.go",
			"integrity_revision.go", "integrity_revision_darwin.go", "integrity_revision_linux.go",
			"timed_completion.go", "timed_completion_test.go", "recovery_completion.go", "recovery_completion_test.go", "completion_context_test.go",
		}, symbols: []string{
			"ReviewerOperationLock", "LockReviewerOperation", "BoundFileCommit", "boundFileCommit", "CommitBoundFile", "CommitBoundFileWithLockWait", "commitBoundFile", "ErrCommitCapability",
			"VerifyPrivateStreamRevision", "VisitVerifiedPage", "PrivateFileRevision", "PrivateChildRevision", "statChangeTime", "verifiedRevision", "currentPrivateInfo",
			"ErrTimedCompletion", "timedCompletion", "receiptComplete", "prepareTimedCompletion", "sealTimedCompletion", "PublishTimedCompletion", "PublishTimedCompletionWithLockWait", "VerifyTimedCompletion", "PublishUntimedCompletionWithLockWait", "VerifyUntimedCompletion", "verifyCompletion", "VerifyCompletionContext",
			"RecoveryCompletionBinding", "recoveryCompletionReceipt", "recoveryCompletionVersion", "recoveryCompletionLimit", "decodeRecoveryReceipt", "validRecoveryCompletion", "PublishRecoveryCompletion", "VerifyRecoveryCompletion", "VerifyRecoveryCompletionContext", "verifyRecoveryReceipt",
		}},
	} {
		for _, name := range scope.files {
			path := filepath.Join(scope.dir, name)
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Errorf("retired storage owner remains: %s (%v)", path, err)
			}
		}
		retired := map[string]bool{}
		for _, name := range scope.symbols {
			retired[name] = true
		}
		paths, err := filepath.Glob(filepath.Join(scope.dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if len(paths) == 0 {
			t.Fatalf("empty owner scope: %s", scope.dir)
		}
		for _, path := range paths {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && retired[id.Name] {
					t.Errorf("retired storage symbol %s in %s", id.Name, path)
				}
				return true
			})
		}
	}
}

func TestOrphanStorageRetirementKeepsSharedOwners(t *testing.T) {
	for _, path := range []string{
		"inventory_writer.go", "inventory_writer_test.go", "inventory_writer_process_test.go",
		"../../internal/publication/completion.go", "../../internal/publication/completion_test.go", "../../internal/publication/stream_digest.go",
	} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			t.Errorf("shared owner removed: %s (%v)", path, err)
		}
	}
	f, err := parser.ParseFile(token.NewFileSet(), "census_runner.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "censusPathWithin" {
			return
		}
	}
	t.Fatal("retained censusPathWithin helper removed")
}
