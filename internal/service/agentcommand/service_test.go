package agentcommand

import (
	"context"
	"errors"
	"game-panel/internal/apperr"
	"game-panel/internal/model/entity"
	"game-panel/internal/protocol"
	"game-panel/internal/repository"
	taskrepo "game-panel/internal/repository/task"
	taskservice "game-panel/internal/service/task"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type fakeAgent struct {
	isOnline bool
	sendErr  error
	sent     []string
}

// IsOnline 返回模拟 Agent 的在线状态。
func (a *fakeAgent) IsOnline(uint64) bool { return a.isOnline }

// Send 记录下发的命令 ID 并返回预设错误。
func (a *fakeAgent) Send(_ uint64, commandID string, _ protocol.CmdPayload) error {
	a.sent = append(a.sent, commandID)
	return a.sendErr
}

type fakeNotifier struct{ events []string }

// Publish 记录测试期间推送的事件类型。
func (n *fakeNotifier) Publish(_ uint64, eventType string, _ any) {
	n.events = append(n.events, eventType)
}

func newTestService(t *testing.T) (*service, *fakeAgent, taskrepo.Repository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{TranslateError: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.Task{}, &entity.TaskLog{}); err != nil {
		t.Fatal(err)
	}
	repo := taskrepo.NewRepository(db)
	agent := &fakeAgent{isOnline: true}
	tasks := taskservice.NewService(repo, repository.NewTransaction(db), &fakeNotifier{})
	return NewService(tasks, agent).(*service), agent, repo
}

// deployCmd 构造游戏部署测试命令。
func deployCmd() Command {
	return Command{
		Spec: taskservice.Spec{
			UserID: 1, ServerID: 7, TaskType: entity.TaskTypeGameDeploy, TaskName: "部署饥荒",
			ResourceType: entity.TaskResourceServer, ResourceID: 7,
		},
		Payload: protocol.CmdPayload{Action: protocol.ActionDeploy},
	}
}

// bizCode 提取业务错误码，非业务错误返回零。
func bizCode(err error) int {
	var be *apperr.BizError
	if errors.As(err, &be) {
		return be.Code
	}
	return 0
}

// TestDispatchSucceeded 验证命令互斥、日志保存和成功回调。
func TestDispatchSucceeded(t *testing.T) {
	s, agent, repo := newTestService(t)
	ctx := context.Background()

	var handled *entity.Task
	cmd := deployCmd()
	cmd.OnSuccess = func(_ context.Context, task *entity.Task, _ protocol.Result) error {
		handled = task
		return nil
	}

	task, err := s.Dispatch(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(ctx, deployCmd()); bizCode(err) != 409 {
		t.Fatalf("重复下发应返回 409，got %v", err)
	}

	s.OnAck(7, agent.sent[0], protocol.Ack{IsAccepted: true})
	s.OnAck(7, agent.sent[0], protocol.Ack{IsAccepted: true})
	got, _ := repo.GetByID(ctx, 1, task.ID)
	if got.Status != entity.TaskStatusRunning || got.Stage != entity.TaskStageExecuting {
		t.Fatalf("确认后 status=%s stage=%s", got.Status, got.Stage)
	}

	s.OnLog(7, agent.sent[0], protocol.Log{Content: "[INFO] 开始部署"})
	logs, _ := repo.ListLogs(ctx, task.ID, 0, 10)
	if len(logs) != 1 || logs[0].Content != "[INFO] 开始部署" {
		t.Fatalf("logs = %+v", logs)
	}

	s.OnResult(7, agent.sent[0], protocol.Result{Action: protocol.ActionDeploy, IsSuccess: true})
	got, _ = repo.GetByID(ctx, 1, task.ID)
	if got.Status != entity.TaskStatusSucceeded || got.ActiveKey != nil {
		t.Fatalf("结束后 status=%s activeKey=%v", got.Status, got.ActiveKey)
	}
	if handled == nil || handled.ID != task.ID || handled.ResourceID != cmd.ResourceID {
		t.Fatalf("成功处理未执行或参数丢失：%+v", handled)
	}

	if _, err := s.Dispatch(ctx, deployCmd()); err != nil {
		t.Fatalf("结束后应可再次下发：%v", err)
	}
}

// TestDispatchFailures 验证命令异常和平台重启后的任务收尾。
func TestDispatchFailures(t *testing.T) {
	ctx := context.Background()

	t.Run("Agent 离线", func(t *testing.T) {
		s, agent, _ := newTestService(t)
		agent.isOnline = false
		if _, err := s.Dispatch(ctx, deployCmd()); bizCode(err) != 409 {
			t.Fatalf("got %v", err)
		}
		if len(agent.sent) != 0 {
			t.Fatal("离线时不应下发")
		}
	})

	t.Run("下发失败", func(t *testing.T) {
		s, agent, repo := newTestService(t)
		agent.sendErr = errors.New("断开")
		if _, err := s.Dispatch(ctx, deployCmd()); bizCode(err) != 409 {
			t.Fatalf("got %v", err)
		}
		tasks, _ := repo.ListActive(ctx, 1, 0)
		if len(tasks) != 0 {
			t.Fatal("下发失败的任务应已结束")
		}
	})

	t.Run("Agent 拒绝", func(t *testing.T) {
		s, agent, repo := newTestService(t)
		task, _ := s.Dispatch(ctx, deployCmd())
		s.OnAck(7, agent.sent[0], protocol.Ack{IsAccepted: false, Reason: "已有命令在执行"})
		got, _ := repo.GetByID(ctx, 1, task.ID)
		if got.Status != entity.TaskStatusFailed || got.ErrorMessage != "Agent 拒绝执行：已有命令在执行" {
			t.Fatalf("status=%s msg=%s", got.Status, got.ErrorMessage)
		}
	})

	t.Run("连接中断后迟到的结果被忽略", func(t *testing.T) {
		s, agent, repo := newTestService(t)
		task, _ := s.Dispatch(ctx, deployCmd())
		s.OnAck(7, agent.sent[0], protocol.Ack{IsAccepted: true})
		s.OnInterrupted(7, agent.sent[0], "断开")
		s.OnResult(7, agent.sent[0], protocol.Result{IsSuccess: true})
		got, _ := repo.GetByID(ctx, 1, task.ID)
		if got.Status != entity.TaskStatusFailed {
			t.Fatalf("status=%s", got.Status)
		}
	})

	t.Run("成功处理出错时任务失败", func(t *testing.T) {
		s, agent, repo := newTestService(t)
		cmd := deployCmd()
		cmd.OnSuccess = func(context.Context, *entity.Task, protocol.Result) error { return errors.New("写库失败") }
		task, _ := s.Dispatch(ctx, cmd)
		s.OnResult(7, agent.sent[0], protocol.Result{IsSuccess: true})
		got, _ := repo.GetByID(ctx, 1, task.ID)
		if got.Status != entity.TaskStatusFailed {
			t.Fatalf("status=%s", got.Status)
		}
	})

	t.Run("平台重启后待执行的命令标记失败", func(t *testing.T) {
		s, _, repo := newTestService(t)
		task, _ := s.Dispatch(ctx, deployCmd())
		if err := s.tasks.Recover(ctx, func(uint64) { t.Fatal("命令不应重新执行") }); err != nil {
			t.Fatal(err)
		}
		got, _ := repo.GetByID(ctx, 1, task.ID)
		if got.Status != entity.TaskStatusFailed || got.ActiveKey != nil {
			t.Fatalf("status=%s", got.Status)
		}
	})
}
