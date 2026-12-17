package agentclient

import (
	"encoding/json"
	"errors"
	"game-panel/internal/protocol"
	"os"
)

type commandRecord struct {
	ID     uint64          `json:"id"`
	Result protocol.Result `json:"result"`
}

// loadCommand 读取最近的命令记录，文件缺失时返回零值。
func loadCommand(path string) (commandRecord, error) {
	var record commandRecord
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return record, nil
	}
	if err != nil {
		return record, err
	}
	err = json.Unmarshal(data, &record)
	return record, err
}

// save 原子替换命令记录，失败时仅保存通用错误信息。
func (r commandRecord) save(path string) error {
	if !r.Result.IsSuccess {
		r.Result.Error = "命令执行失败或结果未知"
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", data, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
