package request

type SearchModReq struct {
	Keyword  string `form:"keyword" binding:"max=64"`
	Sort     string `form:"sort,default=popular" binding:"oneof=popular trend recent updated vote"`
	Cursor   string `form:"cursor" binding:"max=255"`
	PageSize int    `form:"pageSize,default=24" binding:"min=1,max=48"`
}

type ListModReq struct {
	Page     int `form:"page,default=1" binding:"min=1,max=1000000"`
	PageSize int `form:"pageSize,default=24" binding:"min=1,max=50"`
}

type ModIDReq struct {
	ModID string `json:"modID" uri:"modID" binding:"modid"`
}
