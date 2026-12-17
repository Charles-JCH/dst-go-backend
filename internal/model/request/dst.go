package request

type InitDstReq struct {
	ServerID     uint64 `json:"serverID" binding:"required"`
	Slot         int    `json:"slot" binding:"required,min=1,max=5"`
	ClusterToken string `json:"clusterToken" binding:"notblank,max=255,printascii"`
}

type CreateDstReq struct {
	InitTaskID  uint64   `json:"initTaskID" binding:"required"`
	Name        string   `json:"name" binding:"notblank,max=64,singleline"`
	Description string   `json:"description" binding:"max=255,singleline"`
	Password    string   `json:"password" binding:"max=64,printascii"`
	MaxPlayers  int      `json:"maxPlayers" binding:"required,min=1,max=64"`
	Mods        []string `json:"mods" binding:"max=200,dive,max=20"`
}

type UpdateDstReq struct {
	Name         string    `json:"name" binding:"notblank,max=64,singleline"`
	Description  *string   `json:"description" binding:"omitempty,max=255,singleline"`
	Password     *string   `json:"password" binding:"omitempty,max=64,printascii"`
	MaxPlayers   int       `json:"maxPlayers" binding:"required,min=1,max=64"`
	ClusterToken *string   `json:"clusterToken" binding:"omitempty,notblank,max=255,printascii"`
	Mods         *[]string `json:"mods" binding:"omitempty,max=200,dive,max=20"`
}

type ListDstReq struct {
	ServerID uint64 `form:"serverID"`
	Page     int    `form:"page,default=1" binding:"min=1,max=1000000"`
	PageSize int    `form:"pageSize,default=20" binding:"min=1,max=100"`
}

type DeleteDstReq struct {
	IsRecordOnly bool `form:"recordOnly"`
}

type SaveDstWorldReq struct {
	Shard     string            `json:"shard"`
	Overrides map[string]string `json:"overrides" binding:"max=300"`
}
