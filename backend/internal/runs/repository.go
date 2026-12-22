package runs

import (
	"context"
	"errors"
)

var ErrRunNotFound = errors.New("run没找到")

var ErrRunDeleted = errors.New("run已删除")

var ErrExecutionResultConflict = errors.New(
	"run有问题",
)

type RunRepository interface {
	Create(ctx context.Context, run *Run) error

	UpdateSession(
		ctx context.Context,
		runID string,
		session *Session,
	) error

	UpdateStatus(
		ctx context.Context,
		runID string,
		status RunStatus,
	) error

	GetByID(ctx context.Context, runID string) (*Run, error)

	UpdateExecutionResult(
		ctx context.Context,
		runID string,
		status RunStatus,
		result string,
		executionError *string,
	) error

	CreateWithOutbox(
		ctx context.Context,
		run *Run,
		message *OutboxMessage,
	) error
	//这里是后续如果我们需要持续往前端推送事件就重启
	// AddStep(
	// 	ctx context.Context,
	// 	runID string,
	// 	step *Step,
	// ) error

	List(ctx context.Context) ([]RunListItem, error)

	DeleteWithOutbox(ctx context.Context, runID string, message *OutboxMessage) error
	// UpdateStep(
	// 	ctx context.Context,
	// 	runID string,
	// 	step *Step,
	// ) error
}
