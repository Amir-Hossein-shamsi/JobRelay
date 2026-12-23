package rabbitmq

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const QueueName = "jobrelay.jobs"

type Message struct {
	EventID   string `json:"event_id"`
	JobID     string `json:"job_id"`
	AttemptNo int    `json:"attempt_no"`
}

type Client struct {
	conn     *amqp.Connection
	ch       *amqp.Channel
	confirms chan amqp.Confirmation
	returns  chan amqp.Return
}

func Dial(url string) (*Client, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, err
	}
	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		ch.Close()
		conn.Close()
		return nil, err
	}
	_, err = ch.QueueDeclare(QueueName, true, false, false, false, nil)
	if err != nil {
		ch.Close()
		conn.Close()
		return nil, err
	}
	return &Client{
		conn:     conn,
		ch:       ch,
		confirms: ch.NotifyPublish(make(chan amqp.Confirmation, 16)),
		returns:  ch.NotifyReturn(make(chan amqp.Return, 16)),
	}, nil
}

func (c *Client) Close() {
	if c.ch != nil {
		c.ch.Close()
	}
	if c.conn != nil {
		c.conn.Close()
	}
}

func (c *Client) Publish(ctx context.Context, msg Message) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	err = c.ch.PublishWithContext(ctx, "", QueueName, true, false, amqp.Publishing{
		DeliveryMode: amqp.Persistent,
		ContentType:  "application/json",
		Body:         body,
		MessageId:    msg.EventID,
	})
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ret := <-c.returns:
		return fmt.Errorf("unroutable publish: %s", ret.ReplyText)
	case conf := <-c.confirms:
		if !conf.Ack {
			return fmt.Errorf("publish not confirmed")
		}
		select {
		case ret := <-c.returns:
			return fmt.Errorf("unroutable publish: %s", ret.ReplyText)
		default:
			return nil
		}
	case <-time.After(10 * time.Second):
		return fmt.Errorf("publish confirm timeout")
	}
}

func (c *Client) Consume(prefetch int) (<-chan amqp.Delivery, error) {
	if err := c.ch.Qos(prefetch, 0, false); err != nil {
		return nil, err
	}
	return c.ch.Consume(QueueName, "", false, false, false, false, nil)
}
