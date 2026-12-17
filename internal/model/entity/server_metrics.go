package entity

import "time"

type ServerMetrics struct {
	Time       time.Time `json:"t"`
	CPUPercent float64   `json:"cpu"`
	RAMUsed    int64     `json:"ram"`
	DiskUsed   int64     `json:"disk"`
	Load1      float64   `json:"load"`
	NetRx      int64     `json:"rx"`
	NetTx      int64     `json:"tx"`
}
