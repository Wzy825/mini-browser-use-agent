
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	agentExchange = "agent.exchange"

	executeQueue      = "agent.execute"
	executeRoutingKey = "agent.execute"

	resultQueue      = "agent.result"
	resultRoutingKey = "agent.result"
)

type RabbitMQClient struct {
	connection     *amqp.Connection
	publishChannel *amqp.Channel
	consumeChannel *amqp.Channel

	confirms chan amqp.Confirmation
	publishMu sync.Mutex
}

// NewRabbitMQClient 建立 RabbitMQ 连接并初始化消息拓扑。
func NewRabbitMQClient(url string) (*RabbitMQClient, error) {
	// 1. 建立连接
	connection, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}

	// 2. 创建发布消息的 Channel
	publishChannel, err := connection.Channel()
	if err != nil {
		connection.Close()
		return nil, err
	}

	// 3. 创建消费消息的 Channel
	consumeChannel, err := connection.Channel()
	if err != nil {
		publishChannel.Close()
		connection.Close()
		return nil, err
	}

	client := &RabbitMQClient{
		connection:     connection,
		publishChannel: publishChannel,
		consumeChannel: consumeChannel,
	}

	// 4. 声明 Direct Exchange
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
		client.Close()
		return nil, err
	}

	// 5. 声明请求队列
	_, err = publishChannel.QueueDeclare(
		executeQueue,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		client.Close()
		return nil, err
	}

	// 6. 声明结果队列
	_, err = publishChannel.QueueDeclare(
		resultQueue,
		true,
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		client.Close()
		return nil, err
	}

	// 7. 绑定队列和 Routing Key
	err = publishChannel.QueueBind(
		executeQueue,
		executeRoutingKey,
		agentExchange,
		false,
		nil,
	)
	if err != nil {
		client.Close()
		return nil, err
	}

	err = publishChannel.QueueBind(
		resultQueue,
		resultRoutingKey,
		agentExchange,
		false,
		nil,
	)
	if err != nil {
		client.Close()
		return nil, err
	}

	// 8. 开启 Publisher Confirm
	if err = publishChannel.Confirm(false); err != nil {
		client.Close()
		return nil, err
	}

	client.confirms = publishChannel.NotifyPublish(
		make(chan amqp.Confirmation, 1),
	)

	// 9. 设置消费预取数量为 1
	if err = consumeChannel.Qos(1, 0, false); err != nil {
		client.Close()
		return nil, err
	}

	log.Println("RabbitMQ connected successfully")

	return client, nil
}

// PublishExecute 将 Go 的执行请求发送给 Python。
func (c *RabbitMQClient) PublishExecute(
	ctx context.Context,
	request AgentExecuteRequest,
) error {
	c.publishMu.Lock()
	defer c.publishMu.Unlock()

	// 1. 将请求结构体序列化为 JSON
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}

	// 2. 发布消息
	err = c.publishChannel.PublishWithContext(
		ctx,
		agentExchange,
		executeRoutingKey,
		true,
		false,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Timestamp:    time.Now().UTC(),
			Body:         body,
		},
	)
	if err != nil {
		return err
	}

	// 3. 等待 RabbitMQ 确认接收
	select {
	case confirmation, ok := <-c.confirms:
		if !ok {
			return errors.New("rabbitmq publisher confirm channel closed")
		}

		if !confirmation.Ack {
			return errors.New("rabbitmq rejected published message")
		}

		log.Printf(
			"Request published: message_id=%s, run_id=%s",
			request.MessageID,
			request.RunID,
		)

		return nil

	case <-ctx.Done():
		return ctx.Err()
	}
}

// ConsumeResults 持续消费 Python 返回的执行结果。
func (c *RabbitMQClient) ConsumeResults(ctx context.Context) error {
	messages, err := c.consumeChannel.ConsumeWithContext(
		ctx,
		resultQueue,
		"",
		false, // autoAck：关闭自动 ACK
		false,
		false,
		false,
		nil,
	)
	if err != nil {
		return err
	}

	log.Println("Go result consumer started")

	for {
		select {
		case <-ctx.Done():
			return nil

		case message, ok := <-messages:
			if !ok {
				return errors.New("rabbitmq result consumer channel closed")
			}

			var result AgentExecuteResult

			// 1. 解析 Python 返回的 JSON
			if err := json.Unmarshal(message.Body, &result); err != nil {
				log.Printf("Invalid AgentExecuteResult: %v", err)

				// 格式错误的消息不再重新入队
				if rejectErr := message.Reject(false); rejectErr != nil {
					log.Printf("Reject message failed: %v", rejectErr)
				}
				continue
			}

			// 2. 打印执行结果
			log.Printf(
				"Received Agent result: message_id=%s, run_id=%s, status=%s, result=%s, error=%v",
				result.MessageID,
				result.RunID,
				result.Status,
				result.Result,
				result.Error,
			)

			// 3. 处理成功后 ACK
			if err := message.Ack(false); err != nil {
				log.Printf("ACK result failed: %v", err)
			}
		}
	}
}

// Close 释放 RabbitMQ 资源。
func (c *RabbitMQClient) Close() {
	if c.consumeChannel != nil {
		_ = c.consumeChannel.Close()
	}

	if c.publishChannel != nil {
		_ = c.publishChannel.Close()
	}

	if c.connection != nil {
		_ = c.connection.Close()
	}
}
