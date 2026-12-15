package runs

import (
	"context"
	"fmt"
	"time"
)

type MessagePublisher interface {
    PublishRaw(
        ctx context.Context,
        routingKey string,
        payload []byte,
    ) error
}

type OutboxPublisher struct {
    repo      OutboxRepository
    publisher MessagePublisher

    batchSize    int
    pollInterval time.Duration
}

func NewOutboxPublisher(
    repo OutboxRepository,
    publisher MessagePublisher,
    batchSize int,
    pollInterval time.Duration,
) *OutboxPublisher {
    return &OutboxPublisher{
        repo:         repo,
        publisher:    publisher,
        batchSize:    batchSize,
        pollInterval: pollInterval,
    }
}

func (p *OutboxPublisher) publishBatch(ctx context.Context) error {
    messages, err := p.repo.GetPendingMessages(ctx, p.batchSize)
    if err != nil {
        return err
    }

    for _, message := range messages {
        err := p.publisher.PublishRaw(
            ctx,
            message.RoutingKey,
            []byte(message.Payload),
        )

        if err != nil {
			recordErr := p.repo.RecordPublishFailure(
				ctx,
				message.MessageID,
				err,
			)
			if recordErr != nil {
				return recordErr
			}

			continue
		}

		markErr := p.repo.MarkPublished(
			ctx,
			message.MessageID,
		)
		if markErr != nil {
			return markErr
		}
    }

    return nil
}

func (p *OutboxPublisher) Run(ctx context.Context) error {
	if p.batchSize <= 0 {
		return fmt.Errorf("batch size must be greater than zero")
	}

	if p.pollInterval <= 0 {
		return fmt.Errorf("poll interval must be greater than zero")
	}

    ticker := time.NewTicker(p.pollInterval)
    defer ticker.Stop()

    for {
        if err := p.publishBatch(ctx); err != nil {
            return err
        }

        select {
        case <-ctx.Done():
            return ctx.Err()

        case <-ticker.C:
            // 到达下一轮轮询时间
        }
    }
}