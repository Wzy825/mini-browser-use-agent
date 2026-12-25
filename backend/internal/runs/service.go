package runs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"minibrowser/backend/internal/agent"
)

var (
	ErrInvalidGoal     = errors.New("goal is required")
	ErrInvalidStartURL = errors.New("invalid start URL")
)

// AgentRequestPublisher 定义任务消息发布能力。
type AgentRequestPublisher interface {
	PublishExecute(
		ctx context.Context,
		request agent.AgentExecuteRequest,
	) error
}

type RunService struct {
	repo RunRepository
}

func NewRunService(
	repo RunRepository,
) *RunService {
	return &RunService{
		repo: repo,
	}
}

func (s *RunService) CreateRun(
	ctx context.Context,
	req CreateRunRequest,
) (*CreateRunResponse, error) {

	// 1. 校验输入
	if strings.TrimSpace(req.Goal) == "" {
		return nil, ErrInvalidGoal
	}

	req.StartURL = strings.TrimSpace(req.StartURL)

	if req.StartURL != "" {
		parsedURL, err := url.ParseRequestURI(req.StartURL)
		if err != nil || parsedURL.Host == "" ||
			(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
			return nil, ErrInvalidStartURL
		}
	}

	// 2. 生成 RunID
	runID, err := generateRunID()
	if err != nil {
		return nil, fmt.Errorf("generate run id: %w", err)
	}

	messageID, err := generateMessageID()
	if err != nil {
		return nil, fmt.Errorf("generate message id: %w", err)
	}

	now := time.Now().UTC()

	// 3. 初始化 Run
	run := &Run{
		ControlDetail: ControlDetail{WorkflowID: req.WorkflowID, ProfileID: req.ProfileID, ConfirmSensitive: req.ConfirmSensitive},
		ExpectedTitle: strings.TrimSpace(req.ExpectedTitle),
		RunID:         runID,
		Goal:          req.Goal,
		StartURL:      req.StartURL,
		Status:        RunStatusPending,
		Session:       nil,
		Steps:         make([]Step, 0),
		CreatedAt:     now,
	}
	// 6. 构造发送给 Python 的请求
	request := agent.AgentExecuteRequest{
		MessageID:        messageID,
		ProfileID:        req.ProfileID,
		ConfirmSensitive: req.ConfirmSensitive,
		RunID:            runID,
		Goal:             req.Goal,
		StartURL:         req.StartURL,
		Timestamp:        now,
	}

	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("marshl agent request: %w", err)
	}

	message := &OutboxMessage{
		MessageID:  messageID,
		RunID:      runID,
		RoutingKey: "agent.execute",
		Payload:    string(payload),
		Status:     OutboxStatusPending,
		Attempts:   0,
		CreatedAt:  now,
	}

	if err := s.repo.CreateWithOutbox(ctx, run, message); err != nil {
		return nil, fmt.Errorf("create run with outbox: %w", err)
	}
	// 5. 生成消息 ID

	// 7. 发布任务消息
	// 8. 返回创建结果
	return &CreateRunResponse{
		RunID:  run.RunID,
		Status: run.Status,
	}, nil
}

func (s *RunService) GetRun(
	ctx context.Context,
	runID string,
) (*GetRunResponse, error) {

	// 1. 查询 Run
	run, err := s.repo.GetByID(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}

	// 2. 转换成接口响应
	return &GetRunResponse{
		ControlDetail: run.ControlDetail,
		RunID:         run.RunID,
		Status:        run.Status,
		Session:       run.Session,
		Steps:         run.Steps,
		Result:        run.Result,
		Error:         run.Error,
	}, nil
}

func (s *RunService) ListRuns(
	ctx context.Context,
) (*ListRunsResponse, error) {
	items, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}

	return &ListRunsResponse{
		Total: len(items),
		Items: items,
	}, nil
}

func (s *RunService) HandleExecutionResult(
	ctx context.Context,
	result agent.AgentExecuteResult,
) error {
	// Worker 通知任务开始执行。
	if result.Status == agent.ExecuteStatusRunning {
		err := s.repo.UpdateStatus(
			ctx,
			result.RunID,
			RunStatusRunning,
		)
		if errors.Is(err, ErrRunDeleted) {
			return nil
		}
		return classifyExecutionResultError(err)
	}

	// 将 Agent 状态转换为 Go 端状态。
	status, err := ToRunStatus(result.Status)
	if err != nil {
		// 不支持的状态属于永久错误。
		return fmt.Errorf("%w: %w", agent.ErrPermanentResult, err)
	}

	// 保存最终执行结果。
	err = s.repo.UpdateExecutionResult(
		ctx,
		result.RunID,
		status,
		result.Result,
		result.Error,
	)
	if errors.Is(err, ErrRunDeleted) {
		return nil
	}

	return classifyExecutionResultError(err)
}

// HandleControlEvent applies confirmed transitions through the repository.
func (s *RunService) HandleControlEvent(ctx context.Context, event agent.AgentControlEvent) error {
	if event.MessageID == "" || event.RunID == "" {
		return fmt.Errorf("%w: invalid control event", agent.ErrPermanentResult)
	}
	repo, ok := s.repo.(interface {
		ApplyControlEvent(context.Context, agent.AgentControlEvent) error
	})
	if !ok {
		return fmt.Errorf("%w: control repository unavailable", agent.ErrPermanentResult)
	}
	return classifyExecutionResultError(repo.ApplyControlEvent(ctx, event))
}

func (s *RunService) DeleteRun(ctx context.Context, runID string) error {
	messageID, err := generateMessageID()
	if err != nil {
		return fmt.Errorf("generate cancel message id: %w", err)
	}

	payload, err := json.Marshal(map[string]string{"run_id": runID})
	if err != nil {
		return fmt.Errorf("marshal cancel request: %w", err)
	}

	message := &OutboxMessage{
		MessageID:  messageID,
		RunID:      runID,
		RoutingKey: "agent.cancel",
		Payload:    string(payload),
		Status:     OutboxStatusPending,
		CreatedAt:  time.Now().UTC(),
	}
	if err := s.repo.DeleteWithOutbox(ctx, runID, message); err != nil {
		return fmt.Errorf("delete run with cancel outbox: %w", err)
	}
	return nil
}

// classifyExecutionResultError 将 Repository 错误分类，
// 供 RabbitMQ Consumer 判断是否重试。
func classifyExecutionResultError(err error) error {
	if err == nil {
		return nil
	}

	// Run 不存在：重试也无法解决。
	if errors.Is(err, agent.ErrPermanentResult) {
		return err
	}
	if errors.Is(err, ErrRunNotFound) {
		return fmt.Errorf("%w: %w", agent.ErrPermanentResult, err)
	}

	// 结果冲突：属于业务状态问题，不应该无限重试。
	if errors.Is(err, ErrExecutionResultConflict) {
		return fmt.Errorf("%w: %w", agent.ErrPermanentResult, err)
	}

	// 其他错误暂按临时错误处理，交给 RabbitMQ 有限重试。
	return fmt.Errorf("%w: %w", agent.ErrTemporaryResult, err)
}

func generateRunID() (string, error) {
	bytes := make([]byte, 16)

	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}

	return "run_" + hex.EncodeToString(bytes), nil
}

func generateMessageID() (string, error) {
	bytes := make([]byte, 16)

	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}

	return "msg_" + hex.EncodeToString(bytes), nil
}
