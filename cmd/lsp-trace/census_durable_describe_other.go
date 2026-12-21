//go:build !darwin

package main

import (
	"fmt"
	"io"
)

func runCensusDurableDescribe(_ []string, _ io.Reader, _ io.Writer, diagnostic io.Writer) int {
	fmt.Fprintln(diagnostic, "normal-folder durable Describe currently requires Darwin")
	return 1
}
