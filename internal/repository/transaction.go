package repository

import (
	"context"
	"gorm.io/gorm"
)

type txKey struct{}

type Transaction interface {
	ExecTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type gormTransaction struct {
	db *gorm.DB
}

func NewTransaction(db *gorm.DB) Transaction {
	return &gormTransaction{db: db}
}

// ExecTx 在事务中执行回调，回调失败时回滚。
func (t *gormTransaction) ExecTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txCtx := context.WithValue(ctx, txKey{}, tx)
		return fn(txCtx)
	})
}

// GetDBFromCtx 优先使用上下文中的事务，否则使用默认数据库连接。
func GetDBFromCtx(ctx context.Context, defaultDB *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx
	}
	return defaultDB.WithContext(ctx)
}
