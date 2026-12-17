//go:build unix

package agentclient

import (
	"os/exec"
	"syscall"
)

// killWithChildren 为脚本建立独立进程组，取消时终止整组进程。
func killWithChildren(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
