package gonumlouvain

// The neighboring source is immutable receipt evidence, not a live library.
// All frozen commands import this package; their mains and tests must not run.
import (
	"fmt"
	"os"
)

func init() {
	fmt.Fprintln(os.Stderr, "MEMORY_UNSUPPORTED: new live process-tree memory qualification unavailable; historical evidence only")
	os.Exit(2)
}
