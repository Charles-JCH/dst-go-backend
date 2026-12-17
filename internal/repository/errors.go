package repository

import (
	"errors"
	"gorm.io/gorm"
)

var (
	ErrNotFound  = errors.New("记录不存在")
	ErrDuplicate = errors.New("记录已存在")
	ErrBusy      = errors.New("数据库正忙")
)

// WrapError 将记录缺失、唯一键冲突和数据库忙转换为仓储错误。
func WrapError(err error) error {
	var sqliteErr interface{ Code() int }
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	case errors.As(err, &sqliteErr):
		switch sqliteErr.Code() & 0xff {
		case 5, 6:
			return ErrBusy
		}
	}
	return err
}
