package agent

import (
	"context"
	"encoding/json"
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

			var result AgentExecuteResult

			if err := json.Unmarshal(delivery.Body, &result); err != nil {
				_ = delivery.Nack(false, false)
				continue
			}

			if err := handler.HandleExecutionResult(ctx, result); err != nil {
				log.Printf(
					"Handle execution result failed: run_id=%s, message_id=%s, error=%v",
					result.RunID,
					result.MessageID,
					err,
				)

				if nackErr := delivery.Nack(false, false); nackErr != nil {
					log.Printf("Nack failed: %v", nackErr)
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

func (r *RabbitMQClient) PublishRaw(
	ctx context.Context,
	routingKey string,
	payload []byte,
) error {
	r.publishMu.Lock()
	defer r.publishMu.Unlock()

	err := r.publishChannel.PublishWithContext(
		ctx,
		agentExchange,
		routingKey,
		true,
		false,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Body:         payload,
		},
	)
	if err != nil {
		return fmt.Errorf("publish message failed: %w", err)
	}

	confirmation, ok := <- r.confirms
	if !ok {
		return fmt.Errorf("publisher confirm channel closed")
	}

	if !confirmation.Ack {
		return fmt.Errorf("rabbitmq rejected message")
	}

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