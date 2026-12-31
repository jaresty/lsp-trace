// This standalone executable is compiled only by the testgit fixture.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

func main() {
	self, err := os.Executable()
	check(err)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(self), "fixture.json"))
	check(err)
	var config struct{ Git, Counter, Ready string }
	check(json.Unmarshal(raw, &config))
	if config.Ready != "" {
		// This executable IS the blocked Git process. No forwarding child exists
		// in this mode; the resolver's exec.Cmd owns its kill and wait.
		check(os.WriteFile(config.Ready+".tmp", []byte(strconv.Itoa(os.Getpid())), 0600))
		check(os.Rename(config.Ready+".tmp", config.Ready))
		time.Sleep(30 * time.Second) // bounded fail-safe, not a readiness delay
		os.Exit(0)
	}
	if config.Counter != "" {
		f, err := os.OpenFile(config.Counter, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		check(err)
		_, err = f.WriteString("git\n")
		check(err)
		check(f.Close())
	}
	// Configuration is a sidecar, not environment variables. The real Git
	// receives the caller's arguments, environment, working directory and IO.
	cmd := exec.Command(config.Git, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		check(err)
	}
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "testgit fixture:", err)
		os.Exit(125)
	}
}
