package agent

import "context"

type ResultHandler interface {
	HandleExecutionResult(
		ctx context.Context,
		result AgentExecuteResult,
	) error
}
