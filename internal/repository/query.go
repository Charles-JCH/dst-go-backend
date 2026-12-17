package repository

import "gorm.io/gorm"

// RequireAffected 检查写入结果，未命中记录时返回 ErrNotFound。
func RequireAffected(result *gorm.DB) error {
	if result.Error != nil {
		return WrapError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// First 按条件查询首条记录并转换数据库错误。
func First[T any](db *gorm.DB, query string, args ...any) (*T, error) {
	var record T
	if err := db.Where(query, args...).First(&record).Error; err != nil {
		return nil, WrapError(err)
	}
	return &record, nil
}
