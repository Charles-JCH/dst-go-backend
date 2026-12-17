package response

const (
	EventTask        = "task"
	EventTaskLog     = "task_log"
	EventAgentStatus = "agent_status"
	EventSysInfo     = "sysinfo"
	EventMetrics     = "metrics"
)

type AgentStatusResp struct {
	ServerID uint64 `json:"serverID"`
	IsOnline bool   `json:"isOnline"`
}

type SysInfoResp struct {
	ServerID uint64 `json:"serverID"`
	CPU      int    `json:"cpu"`
	RAM      int64  `json:"ram"`
	Disk     int64  `json:"disk"`
	OSName   string `json:"osName"`
	Arch     string `json:"arch"`
}

type ServerMetricsResp struct {
	ServerID uint64 `json:"serverID"`
	MetricsResp
}
