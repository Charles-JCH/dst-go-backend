//go:build !unix

package agentclient

import "os/exec"

// killWithChildren 在非 Unix 平台沿用默认的进程终止方式。
func killWithChildren(_ *exec.Cmd) {}
