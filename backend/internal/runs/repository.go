package runs

import (
	"context"
	"errors"
)

var ErrRunNotFound = errors.New("run not found")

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

	//这里是后续如果我们需要持续往前端推送事件就重启
	// AddStep(
	// 	ctx context.Context,
	// 	runID string,
	// 	step *Step,
	// ) error

	// UpdateStep(
	// 	ctx context.Context,
	// 	runID string,
	// 	step *Step,
	// ) error
}
