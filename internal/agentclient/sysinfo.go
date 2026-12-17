package agentclient

import (
	"bufio"
	"game-panel/internal/protocol"
	"os"
	"runtime"
	"strconv"
	"strings"
)

// CollectSysInfo 采集服务器硬件和系统信息，单项失败时保留零值。
func CollectSysInfo(diskPath string) protocol.SysInfo {
	ramTotal, _ := memInfo()
	diskTotal, _ := diskUsage(diskPath)
	return protocol.SysInfo{
		CPU:    runtime.NumCPU(),
		RAM:    ramTotal,
		Disk:   diskTotal,
		OSName: osName(),
		Arch:   runtime.GOARCH,
	}
}

// memInfo 读取总内存和可用内存，单位为字节。
func memInfo() (total int64, available int64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total = kb * 1024
		case "MemAvailable:":
			available = kb * 1024
		}
	}
	return total, available
}

// osName 从系统发行版信息中读取操作系统名称。
func osName() string {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		value, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME=")
		if !ok {
			continue
		}
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
		return strings.Trim(value, `"'`)
	}
	return ""
}
