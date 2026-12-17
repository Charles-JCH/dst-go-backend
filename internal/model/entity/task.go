package entity

import "time"

const (
	TaskTypeAgentInstall = "agent_install"
	TaskTypeGameDeploy   = "game_deploy"
	TaskTypeGameUpdate   = "game_update"
	TaskTypeDstDelete    = "dst_delete"
	TaskTypeDstInit      = "dst_init"
	TaskTypeDstCreate    = "dst_create"
	TaskTypeDstUpdate    = "dst_update"
	TaskTypeDstStart     = "dst_start"
	TaskTypeDstStop      = "dst_stop"
	TaskTypeDstStatus    = "dst_status"
	TaskTypeDstWorld     = "dst_world"

	TaskResourceServer = "server"
	TaskResourceDst    = "dst"

	TaskStatusPending   = "pending"
	TaskStatusRunning   = "running"
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"

	TaskStageQueued        = "queued"
	TaskStageConnecting    = "connecting"
	TaskStageUploading     = "uploading"
	TaskStageInstalling    = "installing"
	TaskStageWaitingOnline = "waiting_online"

	TaskStageExecuting = "executing"
)

type Task struct {
	BaseModel
	Name         string     `gorm:"type:varchar(128);not null;comment:任务名称" json:"name"`
	Type         string     `gorm:"type:varchar(64);not null;comment:任务类型" json:"type"`
	Status       string     `gorm:"type:varchar(16);not null;default:pending;comment:任务状态(pending:待执行 running:执行中 succeeded:成功 failed:失败)" json:"status"`
	Stage        string     `gorm:"type:varchar(64);comment:当前执行步骤" json:"stage"`
	ResourceType string     `gorm:"type:varchar(64);index:idx_task_user_resource,priority:2;comment:关联资源类型" json:"resourceType"`
	ResourceID   uint64     `gorm:"type:bigint;not null;default:0;index:idx_task_user_resource,priority:3;comment:关联资源ID" json:"resourceID"`
	UserID       uint64     `gorm:"type:bigint;not null;index:idx_task_user_resource,priority:1;comment:所属用户ID" json:"userID"`
	ActiveKey    *string    `gorm:"type:varchar(128);uniqueIndex;comment:进行中任务的唯一键，结束后置空，保证同一服务器同时只有一个 Agent 任务在执行" json:"-"`
	ErrorMessage string     `gorm:"type:text;comment:任务失败原因" json:"errorMessage"`
	StartedAt    *time.Time `gorm:"comment:开始执行时间" json:"startedAt"`
	FinishedAt   *time.Time `gorm:"comment:执行结束时间" json:"finishedAt"`
}

// TableName 返回任务表名。
func (Task) TableName() string {
	return "task"
}
