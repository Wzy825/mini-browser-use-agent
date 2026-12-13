package runs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	repo      RunRepository
	publisher AgentRequestPublisher
}

func NewRunService(
	repo RunRepository,
	publisher AgentRequestPublisher,
) *RunService {
	return &RunService{
		repo:      repo,
		publisher: publisher,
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

	parsedURL, err := url.ParseRequestURI(req.StartURL)
	if err != nil || parsedURL.Host == "" ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
		return nil, ErrInvalidStartURL
	}

	// 2. 生成 RunID
	runID, err := generateRunID()
	if err != nil {
		return nil, fmt.Errorf("generate run id: %w", err)
	}

	// 3. 初始化 Run
	run := &Run{
		RunID:     runID,
		Goal:      req.Goal,
		StartURL:  req.StartURL,
		Status:    RunStatusPending,
		Session:   nil,
		Steps:     make([]Step, 0),
		CreatedAt: time.Now().UTC(),
	}

	// 4. 持久化 Run
	if err := s.repo.Create(ctx, run); err != nil {
		return nil, fmt.Errorf("create run: %w", err)
	}

	// 5. 生成消息 ID
	messageID, err := generateMessageID()
	if err != nil {
		return nil, fmt.Errorf("generate message id: %w", err)
	}

	// 6. 构造发送给 Python 的请求
	request := agent.AgentExecuteRequest{
		MessageID: messageID,
		RunID:     runID,
		Goal:      req.Goal,
		Timestamp: time.Now().UTC(),
	}

	// 7. 发布任务消息
	if err := s.publisher.PublishExecute(ctx, request); err != nil {
		return nil, fmt.Errorf("publish agent request: %w", err)
	}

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
		RunID:   run.RunID,
		Status:  run.Status,
		Session: run.Session,
		Steps:   run.Steps,
		Result:  run.Result,
		Error:   run.Error,
	}, nil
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
