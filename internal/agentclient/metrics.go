package agentclient

import (
	"bufio"
	"game-panel/internal/protocol"
	"os"
	"strconv"
	"strings"
	"time"
)

type MetricsCollector struct {
	diskPath string
	prevCPU  cpuTimes
	prevNet  netBytes
	prevAt   time.Time
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

type netBytes struct {
	rx uint64
	tx uint64
}

func NewMetricsCollector(diskPath string) *MetricsCollector {
	return &MetricsCollector{
		diskPath: diskPath,
		prevCPU:  readCPUTimes(),
		prevNet:  readNetBytes(),
		prevAt:   time.Now(),
	}
}

// Collect 采集资源用量，按采样差值计算 CPU 使用率和网络速率。
func (m *MetricsCollector) Collect() protocol.Metrics {
	now := time.Now()
	cpu := readCPUTimes()
	net := readNetBytes()
	ramTotal, ramAvailable := memInfo()
	_, diskUsed := diskUsage(m.diskPath)

	metrics := protocol.Metrics{
		CPUPercent: cpuPercent(m.prevCPU, cpu),
		RAMUsed:    max(ramTotal-ramAvailable, 0),
		DiskUsed:   diskUsed,
		Load1:      readLoad1(),
	}
	if seconds := now.Sub(m.prevAt).Seconds(); seconds > 0 {
		metrics.NetRx = int64(float64(counterDelta(m.prevNet.rx, net.rx)) / seconds)
		metrics.NetTx = int64(float64(counterDelta(m.prevNet.tx, net.tx)) / seconds)
	}

	m.prevCPU, m.prevNet, m.prevAt = cpu, net, now
	return metrics
}

// readCPUTimes 汇总 CPU 时间，避免重复计算 guest 时间。
func readCPUTimes() cpuTimes {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return cpuTimes{}
	}
	line, _, _ := strings.Cut(string(data), "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return cpuTimes{}
	}
	var t cpuTimes
	for i, field := range fields[1:9] {
		v, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return cpuTimes{}
		}
		t.total += v
		if i == 3 || i == 4 {
			t.idle += v
		}
	}
	return t
}

// cpuPercent 计算两次采样间的 CPU 使用百分比。
func cpuPercent(prev, cur cpuTimes) float64 {
	total := counterDelta(prev.total, cur.total)
	if total == 0 {
		return 0
	}
	busy := total - min(counterDelta(prev.idle, cur.idle), total)
	return float64(busy) * 100 / float64(total)
}

// readNetBytes 汇总非虚拟网卡的收发字节数，避免重复计量。
func readNetBytes() netBytes {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return netBytes{}
	}
	defer f.Close()

	var n netBytes
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		name, stats, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if _, err := os.Stat("/sys/devices/virtual/net/" + name); err == nil {
			continue
		}
		fields := strings.Fields(stats)
		if len(fields) < 9 {
			continue
		}
		rx, rxErr := strconv.ParseUint(fields[0], 10, 64)
		tx, txErr := strconv.ParseUint(fields[8], 10, 64)
		if rxErr != nil || txErr != nil {
			continue
		}
		n.rx += rx
		n.tx += tx
	}
	return n
}

// readLoad1 读取系统最近一分钟的平均负载。
func readLoad1() float64 {
	data, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return load
}

// counterDelta 计算相邻采样的差值，计数器重置时返回零。
func counterDelta(prev, cur uint64) uint64 {
	if cur < prev {
		return 0
	}
	return cur - prev
}
