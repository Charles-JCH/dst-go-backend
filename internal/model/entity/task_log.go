package entity

import "time"

type TaskLog struct {
	ID        uint64    `gorm:"primarykey;autoIncrement;comment:主键ID" json:"id"`
	TaskID    uint64    `gorm:"type:bigint;not null;index;comment:所属任务ID" json:"taskID"`
	Content   string    `gorm:"type:text;not null;comment:日志内容" json:"content"`
	CreatedAt time.Time `gorm:"autoCreateTime;comment:创建时间" json:"createdAt"`
}

// TableName 返回任务日志表名。
func (TaskLog) TableName() string {
	return "task_log"
}
