package dst

import (
	"bytes"
	"embed"
	"game-panel/internal/model/entity"
	"game-panel/internal/protocol"
	"slices"
	"text/template"
)

const (
	shardPortBase = 10888
	slotPortStep  = 10
)

//go:embed templates/*.tmpl
var templateFS embed.FS

var templates = template.Must(template.ParseFS(templateFS, "templates/*.tmpl"))

type clusterINIData struct {
	Name        string
	Description string
	Password    string
	MaxPlayers  int
	MasterPort  int
}

// renderConfig 生成存档配置、分片模组配置和服务器共享下载列表。
func renderConfig(dst *entity.Dst, clusterToken string, serverMods []string) ([]protocol.ConfigFile, error) {
	clusterINI, err := render("cluster.ini.tmpl", clusterINIData{
		Name:        dst.Name,
		Description: dst.Description,
		Password:    dst.Password,
		MaxPlayers:  dst.MaxPlayers,
		MasterPort:  shardPortBase + (dst.Slot-1)*slotPortStep,
	})
	if err != nil {
		return nil, err
	}
	modOverrides, err := render("modoverrides.lua.tmpl", dst.Mods)
	if err != nil {
		return nil, err
	}
	modsSetup, err := render("dedicated_server_mods_setup.lua.tmpl", uniqueSorted(serverMods))
	if err != nil {
		return nil, err
	}

	return []protocol.ConfigFile{
		{Name: protocol.FileClusterINI, Content: clusterINI},
		{Name: protocol.FileClusterToken, Content: clusterToken},
		{Name: protocol.FileMasterModOverrides, Content: modOverrides},
		{Name: protocol.FileCavesModOverrides, Content: modOverrides},
		{Name: protocol.FileModsSetup, Content: modsSetup},
	}, nil
}

// render 渲染指定的存档配置模板。
func render(name string, data any) (string, error) {
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// uniqueSorted 返回已排序去重的切片副本。
func uniqueSorted(items []string) []string {
	result := slices.Clone(items)
	slices.Sort(result)
	return slices.Compact(result)
}
