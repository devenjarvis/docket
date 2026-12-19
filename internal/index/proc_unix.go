//go:build unix

package index

import (
	"os/exec"
	"syscall"
)

// group starts the tool leading its own process group, which a timeout
// kills whole: the tool and anything it started (node workers, go list).
func group(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
}
