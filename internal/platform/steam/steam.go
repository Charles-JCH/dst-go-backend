package steam

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL   = "https://api.steampowered.com"
	defaultTimeout   = 10 * time.Second
	detailsBatchSize = 50
	maxResponseSize  = 8 << 20
	FileTypeItem     = 0
	resultOK         = 1

	defaultQueryType    = 9
	textSearchQueryType = 12
	trendDays           = 7
)

var ErrNotConfigured = errors.New("steam 未配置 api key")

var sortQueryTypes = map[string]uint32{
	"vote":    0,
	"recent":  1,
	"trend":   3,
	"popular": 9,
	"updated": 21,
}

type Config struct {
	APIKey  string
	BaseURL string
	Timeout time.Duration
}

type Client interface {
	SearchMods(ctx context.Context, appID uint32, query SearchQuery) (*SearchResult, error)
	GetMods(ctx context.Context, modIDs []string) ([]Mod, error)
}

type SearchQuery struct {
	Text         string
	Sort         string
	Cursor       string
	Size         int
	RequiredTags []string
}

type SearchResult struct {
	Mods       []Mod
	Total      int
	NextCursor string
}

type Mod struct {
	ID         string
	AppID      uint32
	FileType   int
	Title      string
	PreviewURL string
	Tags       []string
}

type client struct {
	cfg  Config
	http *http.Client
}

type queryFilesInput struct {
	QueryType              uint32   `json:"query_type"`
	AppID                  uint32   `json:"appid"`
	Cursor                 string   `json:"cursor"`
	NumPerPage             int      `json:"numperpage"`
	FileType               int      `json:"filetype"`
	SearchText             string   `json:"search_text,omitempty"`
	Days                   uint32   `json:"days,omitempty"`
	RequiredTags           []string `json:"requiredtags,omitempty"`
	MatchAllTags           bool     `json:"match_all_tags"`
	ReturnDetails          bool     `json:"return_details"`
	ReturnShortDescription bool     `json:"return_short_description"`
}

type fileDetails struct {
	ID         json.Number `json:"publishedfileid"`
	Result     int         `json:"result"`
	AppID      uint32      `json:"consumer_app_id"`
	FileType   int         `json:"file_type"`
	Title      string      `json:"title"`
	PreviewURL string      `json:"preview_url"`
	Tags       []struct {
		Tag string `json:"tag"`
	} `json:"tags"`
}

type publishedFilesResponse struct {
	Response struct {
		Total      int           `json:"total"`
		NextCursor string        `json:"next_cursor"`
		Details    []fileDetails `json:"publishedfiledetails"`
	} `json:"response"`
}

func NewClient(cfg Config) Client {
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultTimeout
	}
	return &client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// SearchMods 按游戏和游标搜索创意工坊，关键词优先于排序选项。
func (c *client) SearchMods(ctx context.Context, appID uint32, query SearchQuery) (*SearchResult, error) {
	if c.cfg.APIKey == "" {
		return nil, ErrNotConfigured
	}

	input := queryFilesInput{
		QueryType:              defaultQueryType,
		AppID:                  appID,
		Cursor:                 query.Cursor,
		NumPerPage:             query.Size,
		FileType:               FileTypeItem,
		SearchText:             query.Text,
		RequiredTags:           query.RequiredTags,
		MatchAllTags:           false,
		ReturnDetails:          true,
		ReturnShortDescription: true,
	}
	if input.Cursor == "" {
		input.Cursor = "*"
	}
	if queryType, ok := sortQueryTypes[query.Sort]; ok {
		input.QueryType = queryType
	}
	if input.QueryType == sortQueryTypes["trend"] {
		input.Days = trendDays
	}
	if query.Text != "" {
		input.QueryType = textSearchQueryType
		input.Days = 0
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("steam 搜索参数序列化失败: %w", err)
	}

	params := url.Values{"key": {c.cfg.APIKey}, "input_json": {string(inputJSON)}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+"/IPublishedFileService/QueryFiles/v1/?"+params.Encode(), nil)
	if err != nil {
		return nil, fmt.Errorf("steam 搜索请求创建失败: %w", err)
	}
	var resp publishedFilesResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}

	result := &SearchResult{
		Mods:       toMods(resp.Response.Details, appID),
		Total:      resp.Response.Total,
		NextCursor: resp.Response.NextCursor,
	}
	if len(result.Mods) == 0 || result.NextCursor == input.Cursor {
		result.NextCursor = ""
	}
	return result, nil
}

// GetMods 分批查询模组详情，省略不存在或下架的条目。
func (c *client) GetMods(ctx context.Context, modIDs []string) ([]Mod, error) {
	mods := make([]Mod, 0, len(modIDs))
	for start := 0; start < len(modIDs); start += detailsBatchSize {
		end := min(start+detailsBatchSize, len(modIDs))
		batch, err := c.getModsBatch(ctx, modIDs[start:end])
		if err != nil {
			return nil, err
		}
		mods = append(mods, batch...)
	}
	return mods, nil
}

// getModsBatch 向 Steam 请求一批模组的详情。
func (c *client) getModsBatch(ctx context.Context, modIDs []string) ([]Mod, error) {
	form := url.Values{"itemcount": {strconv.Itoa(len(modIDs))}}
	for i, id := range modIDs {
		form.Set(fmt.Sprintf("publishedfileids[%d]", i), id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/ISteamRemoteStorage/GetPublishedFileDetails/v1/", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("steam 详情请求创建失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	var resp publishedFilesResponse
	if err := c.do(req, &resp); err != nil {
		return nil, err
	}
	return toMods(resp.Response.Details, 0), nil
}

// do 请求 Steam 并解析响应，避免错误信息泄露 API 密钥。
func (c *client) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("steam 请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("steam 接口返回 %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseSize)).Decode(out); err != nil {
		return fmt.Errorf("steam 响应解析失败: %w", err)
	}
	return nil
}

// toMods 筛选有效条目并将预览图地址转换为 HTTPS。
func toMods(details []fileDetails, searchAppID uint32) []Mod {
	mods := make([]Mod, 0, len(details))
	for _, d := range details {
		if d.Result != 0 && d.Result != resultOK {
			continue
		}
		tags := make([]string, len(d.Tags))
		for i, tag := range d.Tags {
			tags[i] = tag.Tag
		}
		mods = append(mods, Mod{
			ID:         d.ID.String(),
			AppID:      cmp.Or(d.AppID, searchAppID),
			FileType:   d.FileType,
			Title:      d.Title,
			PreviewURL: strings.Replace(d.PreviewURL, "http://", "https://", 1),
			Tags:       tags,
		})
	}
	return mods
}
