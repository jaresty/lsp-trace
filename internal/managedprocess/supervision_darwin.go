//go:build darwin

package managedprocess

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

var errDarwinCensusUnavailable = errors.New("managedprocess: Darwin process group census unavailable")

func censusLocalDarwinGroupPrivateWindow(pid int, _ *privateProviderWindow) GroupCensusObservation {
	return censusLocalDarwinGroup(pid, 64)
}

func localDarwinSupported() bool { return true }

func configureLocalDarwin(cmd *exec.Cmd) error {
	if cmd == nil {
		return errors.New("managedprocess: nil Darwin command")
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

func signalLocalDarwinGroup(pid int, signal os.Signal) error {
	sig, ok := signal.(syscall.Signal)
	if !ok {
		return fmt.Errorf("managedprocess: unsupported Darwin signal %T", signal)
	}
	return syscall.Kill(-pid, sig)
}

func censusLocalDarwinGroup(pid, limit int) GroupCensusObservation {
	return GroupCensusObservation{ProcessGroupID: pid, Limit: limit, NotChecked: true, Err: errDarwinCensusUnavailable}
}
