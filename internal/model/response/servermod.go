package response

type ModResp struct {
	ModID       string `json:"modID"`
	ModName     string `json:"modName"`
	Img         string `json:"img"`
	URL         string `json:"url"`
	IsAdded     bool   `json:"isAdded"`
	IsAvailable bool   `json:"isAvailable"`
}

type ModListResp struct {
	Page     int       `json:"page"`
	PageSize int       `json:"pageSize"`
	Total    int64     `json:"total"`
	List     []ModResp `json:"list"`
}

type ModSearchResp struct {
	List       []ModResp `json:"list"`
	Total      int       `json:"total"`
	NextCursor string    `json:"nextCursor"`
}
