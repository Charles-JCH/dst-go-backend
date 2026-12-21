package response

import "time"

type DashboardResp struct {
	ServerCount       int       `json:"serverCount"`
	OnlineServerCount int       `json:"onlineServerCount"`
	DstCount          int64     `json:"dstCount"`
	RunningDstCount   int64     `json:"runningDstCount"`
	PendingTaskCount  int64     `json:"pendingTaskCount"`
	RunningTaskCount  int64     `json:"runningTaskCount"`
	FailedTaskCount   int64     `json:"failedTaskCount"`
	FailedTaskFrom    time.Time `json:"failedTaskFrom"`
	FailedTaskBefore  time.Time `json:"failedTaskBefore"`
}
