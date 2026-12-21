package dashboard

import (
	"context"
	"game-panel/internal/apperr"
	"game-panel/internal/model/response"
	"game-panel/internal/repository/dashboard"
	"time"
)

type Service interface {
	Overview(ctx context.Context, userID uint64) (*response.DashboardResp, error)
}

type AgentStatus interface {
	IsOnline(serverID uint64) bool
}

type service struct {
	repo  dashboard.Repository
	agent AgentStatus
}

func NewService(repo dashboard.Repository, agent AgentStatus) Service {
	return &service{repo: repo, agent: agent}
}

// Overview 合并用户统计和当前 Agent 连接状态。
func (s *service) Overview(ctx context.Context, userID uint64) (*response.DashboardResp, error) {
	// 列表沿用统计时的时间范围，避免浏览器时钟偏差导致数量不一致。
	before := time.Now().Truncate(time.Millisecond)
	from := before.Add(-24 * time.Hour)
	counts, err := s.repo.Counts(ctx, userID, from, before)
	if err != nil {
		return nil, apperr.Internal(ctx, "控制台统计查询失败", err, "userID", userID)
	}
	resp := &response.DashboardResp{
		DstCount:         counts.DstCount,
		RunningDstCount:  counts.RunningDstCount,
		PendingTaskCount: counts.PendingTaskCount,
		RunningTaskCount: counts.RunningTaskCount,
		FailedTaskCount:  counts.FailedTaskCount,
		FailedTaskFrom:   from,
		FailedTaskBefore: before,
	}
	const limit = 256
	var afterID uint64
	for {
		ids, err := s.repo.ListServerIDs(ctx, userID, afterID, limit)
		if err != nil {
			return nil, apperr.Internal(ctx, "服务器统计查询失败", err, "userID", userID)
		}
		resp.ServerCount += len(ids)
		for _, id := range ids {
			if s.agent.IsOnline(id) {
				resp.OnlineServerCount++
			}
		}
		if len(ids) < limit {
			return resp, nil
		}
		afterID = ids[len(ids)-1]
	}
}
