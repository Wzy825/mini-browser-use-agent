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

	GetByID(ctx context.Context, runID string) (*Run, error)
}
