package request

import "time"

type ListTaskReq struct {
	Page          int       `form:"page,default=1" binding:"min=1,max=1000000"`
	PageSize      int       `form:"pageSize,default=20" binding:"min=1,max=100"`
	Type          string    `form:"type" binding:"omitempty,max=64"`
	Status        string    `form:"status" binding:"omitempty,oneof=pending running succeeded failed"`
	ResourceType  string    `form:"resourceType" binding:"omitempty,oneof=server dst"`
	ResourceID    uint64    `form:"resourceID"`
	CreatedFrom   time.Time `form:"createdFrom"`
	CreatedBefore time.Time `form:"createdBefore"`
}

type ListActiveTaskReq struct {
	BeforeID uint64 `form:"beforeID"`
}

type ListTaskLogReq struct {
	AfterID uint64 `form:"afterID"`
	Limit   int    `form:"limit,default=500" binding:"min=1,max=1000"`
}
