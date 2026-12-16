package runs

import "context"

type OutboxRepository interface {
    GetPendingMessages(
        ctx context.Context,
        limit int,
    ) ([]OutboxMessage, error)

    MarkPublished(
        ctx context.Context,
        messageID string,
    ) error

    RecordPublishFailure(
        ctx context.Context,
        messageID string,
        publishErr error,
    ) error
}