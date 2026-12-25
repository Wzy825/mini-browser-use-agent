package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

type RabbitMQClient struct {
	connection      *amqp.Connection
	publishChannel  *amqp.Channel
	consumerChannel *amqp.Channel

	confirms chan amqp.Confirmation
	returns  chan amqp.Return

	// 保证同一时刻只有一个发布请求等待确认。
	publishMu sync.Mutex
}

const (
	agentExchange = "agent.exchange"

	executeQueue      = "agent.execute"
	executeRoutingKey = "agent.execute"

	resultQueue      = "agent.result"
	resultRoutingKey = "agent.result"

	// 结果重试队列。
	resultRetryQueue      = "agent.result.retry"
	resultRetryRoutingKey = "agent.result.retry"

	// 永久失败消息队列。
	resultDLQ    = "agent.result.dlq"
	resultDLQKey = "agent.result.dlq"

	controlQueue      = "agent.control"
	controlRoutingKey = "agent.control"

	resultRetryCountHeader = "x-agent-retry-count"
	resultFailureReason    = "x-agent-failure-reason"

	resultRetryMaxAttempts = 3
	resultRetryTTL         = int32(5000)
)

func NewRabbitMQClient(url string) (*RabbitMQClient, error) {
	connection, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}

	publishChannel, err := connection.Channel()
	if err != nil {
		connection.Close()
		return nil, err
	}

	consumerChannel, err := connection.Channel()
	if err != nil {
		publishChannel.Close()
		connection.Close()
		return nil, err
	}

	cleanup := func() {
		_ = consumerChannel.Close()
		_ = publishChannel.Close()
		_ = connection.Close()
	}

	err = publishChannel.ExchangeDeclare(
		agentExchange,
		amqp.ExchangeDirect,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	_, err = publishChannel.QueueDeclare(
		executeQueue,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	_, err = publishChannel.QueueDeclare(
		controlQueue,
		true,
		false,
		false,
		false,
		nil,
	)

	if err != nil {
		cleanup()
		return nil, err
	}

	_, err = consumerChannel.QueueDeclare(
		resultQueue,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	// 声明结果重试队列。
	// 消息在队列中等待 5 秒后，通过死信配置返回 resultQueue。
	retryArgs := amqp.Table{
		"x-message-ttl":             resultRetryTTL,
		"x-dead-letter-exchange":    agentExchange,
		"x-dead-letter-routing-key": resultRoutingKey,
	}

	_, err = publishChannel.QueueDeclare(
		resultRetryQueue,
		true,
		false,
		false,
		false,
		retryArgs,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	// 声明死信队列，永久失败的结果消息保存在这里。
	_, err = publishChannel.QueueDeclare(
		resultDLQ,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	err = publishChannel.QueueBind(
		executeQueue,
		executeRoutingKey,
		agentExchange,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	err = consumerChannel.QueueBind(
		resultQueue,
		resultRoutingKey,
		agentExchange,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	err = publishChannel.QueueBind(
		resultRetryQueue,
		resultRetryRoutingKey,
		agentExchange,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	err = publishChannel.QueueBind(
		resultDLQ,
		resultDLQKey,
		agentExchange,
		false,
		nil,
	)
	if err != nil {
		cleanup()
		return nil, err
	}

	err = publishChannel.QueueBind(
		controlQueue,
		controlRoutingKey,
		agentExchange,
		false,
		nil,
	)

	if err != nil {
		cleanup()
		return nil, err
	}

	// 开启 Publisher Confirm。
	err = publishChannel.Confirm(false)
	if err != nil {
		cleanup()
		return nil, err
	}

	// 监听 Broker 的发布确认。
	confirms := publishChannel.NotifyPublish(
		make(chan amqp.Confirmation, 1),
	)

	// 监听无法路由的消息退回。
	returns := publishChannel.NotifyReturn(
		make(chan amqp.Return, 1),
	)

	return &RabbitMQClient{
		connection:      connection,
		publishChannel:  publishChannel,
		consumerChannel: consumerChannel,
		confirms:        confirms,
		returns:         returns,
	}, nil
}

func (r *RabbitMQClient) PublishExecute(
	ctx context.Context,
	request AgentExecuteRequest,
) error {
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("marshal execute request failed: %w", err)
	}

	return r.PublishRaw(ctx, executeRoutingKey, body)
}

func (r *RabbitMQClient) PublishControl(
    ctx context.Context,
    request AgentControlRequest,
) error {
    body, err := json.Marshal(request)

    if err != nil {
        return fmt.Errorf(
            "marshal control request failed: %w",
            err,
        )
    }

    return r.PublishRaw(
        ctx,
        controlRoutingKey,
        body,
    )
}

func (r *RabbitMQClient) ConsumerResults(
	ctx context.Context,
	handler ResultHandler,
) error {
	deliveries, err := r.consumerChannel.Consume(
		resultQueue,
		"",
		false,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return err
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()

		case delivery, ok := <-deliveries:
			if !ok {
				return nil
			}

			var envelope struct {
				MessageType string `json:"message_type"`
			}
			if err := json.Unmarshal(delivery.Body, &envelope); err == nil && envelope.MessageType == "control_event" {
				var event AgentControlEvent
				eventErr := json.Unmarshal(delivery.Body, &event)
				if eventErr == nil {
					if controlHandler, ok := handler.(interface {
						HandleControlEvent(context.Context, AgentControlEvent) error
					}); ok {
						eventErr = controlHandler.HandleControlEvent(ctx, event)
					} else {
						eventErr = fmt.Errorf("%w: control handler unavailable", ErrPermanentResult)
					}
				}
				if eventErr != nil {
					var forwardErr error
					if errors.Is(eventErr, ErrPermanentResult) {
						forwardErr = r.forwardToDLQ(ctx, delivery, eventErr.Error())
					} else {
						forwardErr = r.retryResult(ctx, delivery)
					}
					if forwardErr != nil {
						_ = delivery.Nack(false, true)
						continue
					}
				}
				_ = delivery.Ack(false)
				continue
			}
			var result AgentExecuteResult

			if err := json.Unmarshal(delivery.Body, &result); err != nil {
				log.Printf(
					"Invalid execution result message: message_id=%s, error=%v",
					delivery.MessageId,
					err,
				)

				if forwardErr := r.forwardToDLQ(
					ctx,
					delivery,
					"invalid result message: "+err.Error(),
				); forwardErr != nil {
					log.Printf("Forward invalid message to DLQ failed: %v", forwardErr)
					_ = delivery.Nack(false, true)
					continue
				}

				if ackErr := delivery.Ack(false); ackErr != nil {
					log.Printf("ACK invalid message failed: %v", ackErr)
				}

				continue
			}

			if err := handler.HandleExecutionResult(ctx, result); err != nil {
				log.Printf(
					"Handle execution result failed: run_id=%s, message_id=%s, error=%v",
					result.RunID,
					result.MessageID,
					err,
				)

				var forwardErr error

				if errors.Is(err, ErrPermanentResult) {
					forwardErr = r.forwardToDLQ(
						ctx,
						delivery,
						err.Error(),
					)
				} else {
					forwardErr = r.retryResult(ctx, delivery)
				}

				// 只有转发成功，才能 ACK 原消息。
				if forwardErr != nil {
					log.Printf(
						"Forward result message failed: run_id=%s, message_id=%s, error=%v",
						result.RunID,
						result.MessageID,
						forwardErr,
					)

					_ = delivery.Nack(false, true)
					continue
				}

				if ackErr := delivery.Ack(false); ackErr != nil {
					log.Printf(
						"ACK failed after forwarding: run_id=%s, message_id=%s, error=%v",
						result.RunID,
						result.MessageID,
						ackErr,
					)
				}

				continue
			}

			if err := delivery.Ack(false); err != nil {
				log.Printf(
					"Ack failed: run_id=%s, message_id=%s, error=%v",
					result.RunID,
					result.MessageID,
					err,
				)
				continue
			}

			log.Printf(
				"Execution result processed and ACKed: run_id=%s, message_id=%s",
				result.RunID,
				result.MessageID,
			)
		}
	}
}

// retryResult 将临时失败的结果消息转发到重试队列。
func (r *RabbitMQClient) retryResult(
	ctx context.Context,
	delivery amqp.Delivery,
) error {
	retryCount := getRetryCount(delivery.Headers)

	if retryCount >= resultRetryMaxAttempts {
		return r.forwardToDLQ(
			ctx,
			delivery,
			fmt.Sprintf(
				"maximum retry attempts exceeded: %d",
				resultRetryMaxAttempts,
			),
		)
	}

	headers := cloneHeaders(delivery.Headers)
	headers[resultRetryCountHeader] = int32(retryCount + 1)

	message := deliveryToPublishing(delivery, headers)

	return r.publishMessage(
		ctx,
		resultRetryRoutingKey,
		message,
	)
}

// forwardToDLQ 将永久失败或超过重试次数的消息转发到死信队列。
func (r *RabbitMQClient) forwardToDLQ(
	ctx context.Context,
	delivery amqp.Delivery,
	reason string,
) error {
	headers := cloneHeaders(delivery.Headers)
	headers[resultFailureReason] = reason

	message := deliveryToPublishing(delivery, headers)

	return r.publishMessage(
		ctx,
		resultDLQKey,
		message,
	)
}

// deliveryToPublishing 尽量保留原消息的属性和消息 ID。
func deliveryToPublishing(
	delivery amqp.Delivery,
	headers amqp.Table,
) amqp.Publishing {
	return amqp.Publishing{
		ContentType:     delivery.ContentType,
		ContentEncoding: delivery.ContentEncoding,
		Headers:         headers,
		DeliveryMode:    amqp.Persistent,
		Priority:        delivery.Priority,
		CorrelationId:   delivery.CorrelationId,
		ReplyTo:         delivery.ReplyTo,
		MessageId:       delivery.MessageId,
		Timestamp:       delivery.Timestamp,
		Type:            delivery.Type,
		AppId:           delivery.AppId,
		Body:            delivery.Body,
	}
}

func cloneHeaders(headers amqp.Table) amqp.Table {
	result := make(amqp.Table)

	for key, value := range headers {
		result[key] = value
	}

	return result
}

func getRetryCount(headers amqp.Table) int {
	if headers == nil {
		return 0
	}

	value, exists := headers[resultRetryCountHeader]
	if !exists {
		return 0
	}

	switch count := value.(type) {
	case int:
		return count
	case int8:
		return int(count)
	case int16:
		return int(count)
	case int32:
		return int(count)
	case int64:
		return int(count)
	case uint:
		return int(count)
	case uint8:
		return int(count)
	case uint16:
		return int(count)
	case uint32:
		return int(count)
	case uint64:
		return int(count)
	default:
		return 0
	}
}

// PublishRaw 发布原始消息。
func (r *RabbitMQClient) PublishRaw(
	ctx context.Context,
	routingKey string,
	payload []byte,
) error {
	return r.publishMessage(
		ctx,
		routingKey,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Body:         payload,
		},
	)
}

// publishMessage 使用 Publisher Confirm 确认消息发布。
func (r *RabbitMQClient) publishMessage(
	ctx context.Context,
	routingKey string,
	message amqp.Publishing,
) error {
	r.publishMu.Lock()
	defer r.publishMu.Unlock()

	err := r.publishChannel.PublishWithContext(
		ctx,
		agentExchange,
		routingKey,
		true,
		false,
		message,
	)
	if err != nil {
		return fmt.Errorf("publish message failed: %w", err)
	}

	select {
	case confirmation, ok := <-r.confirms:
		if !ok {
			return fmt.Errorf("publisher confirm channel closed")
		}

		if !confirmation.Ack {
			return fmt.Errorf("rabbitmq rejected message")
		}

	case <-ctx.Done():
		return ctx.Err()
	}

	// 检查是否发生了无法路由的消息退回。
	select {
	case returned, ok := <-r.returns:
		if !ok {
			return fmt.Errorf("publisher return channel closed")
		}

		return fmt.Errorf(
			"message returned: code=%d, reason=%s, exchange=%s, routing_key=%s",
			returned.ReplyCode,
			returned.ReplyText,
			returned.Exchange,
			returned.RoutingKey,
		)

	default:
	}

	return nil
}

func (r *RabbitMQClient) Close() error {
	var firstErr error

	if r.consumerChannel != nil {
		if err := r.consumerChannel.Close(); err != nil {
			firstErr = err
		}
	}

	if r.publishChannel != nil {
		if err := r.publishChannel.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	if r.connection != nil {
		if err := r.connection.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	return firstErr
}
