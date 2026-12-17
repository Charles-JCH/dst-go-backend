package dst

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"game-panel/internal/model/response"
	"game-panel/internal/protocol"
	"maps"
	"slices"
)

const (
	shardMaster = "master"
	shardCaves  = "caves"
)

//go:embed world_options.json
var worldOptionsJSON []byte

var worldCatalog = mustLoadWorldCatalog()

type worldShard struct {
	Options []response.WorldOptionResp `json:"options"`
	Fixed   map[string]string          `json:"fixed"`
	allowed map[string]map[string]bool
}

type levelDataEntry struct {
	Key   string
	Value string
}

// normalizeOverrides 按分片目录校验世界设置，仅保留非默认值。
func normalizeOverrides(shard string, overrides map[string]string) (map[string]string, error) {
	catalog := worldCatalog[shard]
	if catalog == nil {
		return nil, fmt.Errorf("未知的世界设置分片 %s", shard)
	}
	result := make(map[string]string, len(overrides))
	for name, value := range overrides {
		values, ok := catalog.allowed[name]
		if !ok {
			return nil, fmt.Errorf("未知的世界设置 %s", name)
		}
		if !values[value] {
			return nil, fmt.Errorf("世界设置 %s 的值无效", name)
		}
		if value != defaultOf(catalog, name) {
			result[name] = value
		}
	}
	return result, nil
}

// renderWorldFiles 分别生成地面和洞穴的世界配置文件。
func renderWorldFiles(master map[string]string, caves map[string]string) ([]protocol.ConfigFile, error) {
	masterFile, err := renderLevelData(shardMaster, master)
	if err != nil {
		return nil, err
	}
	cavesFile, err := renderLevelData(shardCaves, caves)
	if err != nil {
		return nil, err
	}
	return []protocol.ConfigFile{
		{Name: protocol.FileMasterLevelData, Content: masterFile},
		{Name: protocol.FileCavesLevelData, Content: cavesFile},
	}, nil
}

// renderLevelData 渲染单个分片的 Lua 配置，保留目录外的固定值。
func renderLevelData(shard string, overrides map[string]string) (string, error) {
	catalog := worldCatalog[shard]
	values := maps.Clone(catalog.Fixed)
	for _, o := range catalog.Options {
		value := o.Default
		if v, ok := overrides[o.Name]; ok {
			value = v
		}
		values[o.Name] = `"` + value + `"`
	}

	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	entries := make([]levelDataEntry, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, levelDataEntry{Key: key, Value: values[key]})
	}
	return render("leveldataoverride_"+shard+".lua.tmpl", entries)
}

// mustLoadWorldCatalog 加载世界设置目录并构建白名单，目录无效时终止启动。
func mustLoadWorldCatalog() map[string]*worldShard {
	var catalog map[string]*worldShard
	if err := json.Unmarshal(worldOptionsJSON, &catalog); err != nil {
		panic(fmt.Sprintf("世界设置目录解析失败: %v", err))
	}
	for _, shard := range []string{shardMaster, shardCaves} {
		s := catalog[shard]
		if s == nil {
			panic("世界设置目录缺少分片 " + shard)
		}
		s.allowed = make(map[string]map[string]bool, len(s.Options))
		for _, o := range s.Options {
			values := make(map[string]bool, len(o.Options))
			for _, v := range o.Options {
				values[v.Value] = true
			}
			s.allowed[o.Name] = values
		}
	}
	return catalog
}

// defaultOf 查找指定世界设置项的默认值。
func defaultOf(catalog *worldShard, name string) string {
	for _, o := range catalog.Options {
		if o.Name == name {
			return o.Default
		}
	}
	return ""
}
