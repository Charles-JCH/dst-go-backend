//go:build !linux

package agentclient

// diskUsage 在非 Linux 平台返回零值。
func diskUsage(_ string) (total int64, used int64) { return 0, 0 }
