package storage

import (
	"fmt"
	"net"
	"net/url"
	"strconv"

	"github.com/rabbitmq/amqp091-go"

	"github.com/thec1oud/billing/internal/config"
)

func NewRabbitMQConnection(cfg *config.Config) (*amqp091.Connection, error) {
	conn, err := DialRabbitMQ(cfg)
	if err != nil {
		return nil, fmt.Errorf("rabbitmq connection failed: %w", err)
	}
	return conn, nil
}

func DialRabbitMQ(cfg *config.Config) (*amqp091.Connection, error) {
	conn, err := amqp091.Dial(rabbitMQURI(cfg))
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func rabbitMQURI(cfg *config.Config) string {
	return (&url.URL{
		Scheme: "amqp",
		User:   url.UserPassword(cfg.RabbitMQUser, cfg.RabbitMQPass),
		Host:   net.JoinHostPort(cfg.RabbitMQHost, strconv.Itoa(cfg.RabbitMQPort)),
		Path:   "/",
	}).String()
}
