package entity

type ServerMod struct {
	BaseModel
	ServerID uint64 `gorm:"type:bigint;not null;uniqueIndex:uk_server_mod_server_game_mod,priority:1;comment:所属服务器ID" json:"serverID"`
	GameCode string `gorm:"type:varchar(32);not null;uniqueIndex:uk_server_mod_server_game_mod,priority:2;comment:游戏编码" json:"gameCode"`
	ModID    string `gorm:"type:varchar(20);not null;uniqueIndex:uk_server_mod_server_game_mod,priority:3;comment:创意工坊模组ID" json:"modID"`
	UserID   uint64 `gorm:"type:bigint;not null;index;comment:所属用户ID" json:"userID"`
}

// TableName 返回服务器模组关联表名。
func (ServerMod) TableName() string {
	return "server_mod"
}
