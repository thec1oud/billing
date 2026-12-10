package infra

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"

	"github.com/thec1oud/billing/internal/config"
	"github.com/thec1oud/billing/internal/infra/logger"
	"github.com/thec1oud/billing/internal/infra/storage"
)

type Dependencies struct {
	DB     *pgx.Conn     // single connection, used for migrations
	Pool   *pgxpool.Pool // pooled connections, used by repositories that compose transactions
	Redis  *redis.Client
	Rabbit *amqp091.Connection
}

func (d *Dependencies) Close(ctx context.Context) error {
	if d == nil {
		return nil
	}

	var closeErrors []error
	if d.Rabbit != nil {
		closeErrors = append(closeErrors, d.Rabbit.Close())
	}
	if d.Redis != nil {
		closeErrors = append(closeErrors, d.Redis.Close())
	}
	if d.Pool != nil {
		d.Pool.Close()
	}
	if d.DB != nil {
		closeErrors = append(closeErrors, d.DB.Close(ctx))
	}
	return errors.Join(closeErrors...)
}

func InitDependencies(ctx context.Context, cfg *config.Config) (result *Dependencies, initErr error) {
	deps := &Dependencies{}
	defer func() {
		if initErr != nil {
			if closeErr := deps.Close(context.Background()); closeErr != nil {
				initErr = errors.Join(initErr, fmt.Errorf("close partially initialized dependencies: %w", closeErr))
			}
			result = nil
		}
	}()

	log := logger.ForComponent("infra_container")
	log.Info("Attempting to connect to PostgreSQL...", slog.String("host", cfg.DBHost), slog.Int("port", cfg.DBPort))
	dbConn, err := storage.NewPostgresConnection(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres connection failed: %w", err)
	}
	deps.DB = dbConn
	log.Info("Successfully connected to PostgreSQL!")

	dbPool, err := storage.NewPostgresPool(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres pool connection failed: %w", err)
	}
	deps.Pool = dbPool

	log.Info("Attempting to connect to Redis...", slog.String("host", cfg.RedisHost), slog.Int("port", cfg.RedisPort))
	redisClient, err := storage.NewRedisClient(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("redis connection failed: %w", err)
	}
	deps.Redis = redisClient
	log.Info("Successfully connected to Redis!")

	log.Info("Attempting to connect to RabbitMQ...", slog.String("host", cfg.RabbitMQHost), slog.Int("port", cfg.RabbitMQPort))
	rabbitConn, err := storage.NewRabbitMQConnection(cfg)
	if err != nil {
		return nil, fmt.Errorf("rabbitmq connection failed: %w", err)
	}
	deps.Rabbit = rabbitConn
	log.Info("Successfully connected to RabbitMQ!")

	return deps, nil
}
