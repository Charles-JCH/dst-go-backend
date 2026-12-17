package bootstrap

import (
	"fmt"
	"game-panel/internal/config"
	"game-panel/internal/model/entity"
	"game-panel/internal/platform/database"
	"game-panel/internal/platform/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
	"log/slog"
	"time"
)

var entities = []any{
	&entity.User{},
	&entity.GameEnv{},
	&entity.Server{},
	&entity.Dst{},
	&entity.DstInit{},
	&entity.ServerMod{},
	&entity.Task{},
	&entity.TaskLog{},
}

// InitSQLite 初始化 SQLite 连接并执行数据迁移。
func InitSQLite(cfg config.SQLiteConfig) (*gorm.DB, error) {
	db, err := database.NewSQLite(&database.SQLiteConfig{
		DBPath:          cfg.DBPath,
		MaxOpenConns:    cfg.MaxOpenConns,
		MaxIdleConns:    cfg.MaxIdleConns,
		ConnMaxLifetime: cfg.ConnMaxLifetime,
		ConnMaxIdleTime: cfg.ConnMaxIdleTime,
		Logger:          newGormLogger(cfg.LogLevel),
	})
	if err != nil {
		return nil, fmt.Errorf("sqlite 初始化失败: %w", err)
	}
	if err := migrate(db); err != nil {
		return nil, err
	}
	return db, nil
}

func newGormLogger(level string) gormlogger.Interface {
	return logger.NewGormLogger(level, 200*time.Millisecond, true)
}

// migrate 迁移表结构并写入初始数据，失败时关闭连接。
func migrate(db *gorm.DB) error {
	err := db.AutoMigrate(entities...)
	if err == nil {
		err = seedGameEnv(db)
	}
	if err == nil {
		return nil
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		if closeErr := sqlDB.Close(); closeErr != nil {
			slog.Error("迁移失败后数据库关闭失败", "error", closeErr)
		}
	}
	return fmt.Errorf("数据库迁移失败: %w", err)
}

// seedGameEnv 补充预置游戏环境，保留已有记录。
func seedGameEnv(db *gorm.DB) error {
	envs := []entity.GameEnv{
		{Code: entity.GameCodeDst, Name: "饥荒联机版"},
	}
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&envs).Error
}
