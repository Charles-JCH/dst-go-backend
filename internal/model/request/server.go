package request

type CreateServerReq struct {
	Name     string `json:"name" binding:"notblank,max=64"`
	IP       string `json:"ip" binding:"required"`
	Port     int    `json:"port" binding:"required,min=1,max=65535"`
	Username string `json:"username" binding:"required,linuxuser"`
	Password string `json:"password" binding:"required,max=256"`
}

type UpdateServerReq struct {
	Name     string  `json:"name" binding:"notblank,max=64"`
	Password *string `json:"password" binding:"omitempty,min=1,max=256"`
}

type ListServerReq struct {
	Page     int `form:"page,default=1" binding:"min=1,max=1000000"`
	PageSize int `form:"pageSize,default=20" binding:"min=1,max=100"`
}

type DeployGameReq struct {
	GameCode string `json:"gameCode" binding:"required,max=32"`
}

type UpdateGameReq struct {
	GameCode string `json:"gameCode" binding:"required,max=32"`
}
