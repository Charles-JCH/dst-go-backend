package protocol

import "encoding/json"

const (
	TypePing      = "ping"
	TypeCommand   = "command"
	TypeAck       = "ack"
	TypeLog       = "log"
	TypeResult    = "result"
	TypeUninstall = "uninstall"
	TypeSysInfo   = "sysinfo"

	ActionDeploy = "deploy"
	ActionInit   = "init"
	ActionStart  = "start"
	ActionStop   = "stop"
	ActionUpdate = "update"
	ActionDelete = "delete"
	ActionStatus = "status"
	ActionConfig = "config"

	RejectBusy              = "已有命令在执行"
	RejectInvalidPayload    = "命令参数解析失败"
	RejectRecordUnavailable = "命令执行记录不可用"
	RejectInvalidCommandID  = "命令 ID 无效"
	RejectExpiredCommand    = "命令已过期"

	FileClusterINI         = "cluster.ini"
	FileClusterToken       = "cluster_token.txt"
	FileMasterModOverrides = "Master/modoverrides.lua"
	FileCavesModOverrides  = "Caves/modoverrides.lua"
	FileMasterLevelData    = "Master/leveldataoverride.lua"
	FileCavesLevelData     = "Caves/leveldataoverride.lua"
	FileModsSetup          = "dedicated_server_mods_setup.lua"
)

type Envelope struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type CmdPayload struct {
	Action       string       `json:"action"`
	Slot         int          `json:"slot,omitempty"`
	ClusterToken string       `json:"clusterToken,omitempty"`
	Files        []ConfigFile `json:"files,omitempty"`
}

type ConfigFile struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

type Log struct {
	Content string `json:"content"`
}

type Ack struct {
	IsAccepted bool   `json:"isAccepted"`
	Reason     string `json:"reason,omitempty"`
}

type SysInfo struct {
	CPU    int    `json:"cpu"`
	RAM    int64  `json:"ram"`
	Disk   int64  `json:"disk"`
	OSName string `json:"osName"`
	Arch   string `json:"arch"`
}

type Metrics struct {
	CPUPercent float64 `json:"cpuPercent"`
	RAMUsed    int64   `json:"ramUsed"`
	DiskUsed   int64   `json:"diskUsed"`
	Load1      float64 `json:"load1"`
	NetRx      int64   `json:"netRx"`
	NetTx      int64   `json:"netTx"`
}

type Result struct {
	Action    string `json:"action"`
	Slot      int    `json:"slot,omitempty"`
	IsSuccess bool   `json:"isSuccess"`
	ExitCode  int    `json:"exitCode"`
	Error     string `json:"error,omitempty"`
}
