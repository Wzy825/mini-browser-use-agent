package runs

import "time"

type OutboxStatus string

const (
	OutboxStatusPending   OutboxStatus = "pending"
	OutboxStatusPublished OutboxStatus = "published"
)

type OutboxMessage struct {
	MessageID   string
	RunID       string
	RoutingKey  string
	Payload     string
	Status      OutboxStatus
	Attempts    int
	LastError   *string
	CreatedAt   time.Time
	PublishedAt *time.Time
}