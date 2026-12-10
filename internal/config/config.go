package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type LogTarget string

const (
	DefaultHTTPReadHeaderTimeout = 5 * time.Second
	DefaultHTTPReadTimeout       = 15 * time.Second
	DefaultHTTPWriteTimeout      = 30 * time.Second
	DefaultHTTPIdleTimeout       = 60 * time.Second
	DefaultShutdownTimeout       = 30 * time.Second
)

const (
	TargetConsole LogTarget = "CONSOLE"
	TargetFile    LogTarget = "FILE"
)

type Config struct {
	AppEnv                string
	AppPort               int
	EnableDevEndpoints    bool
	HTTPReadHeaderTimeout time.Duration
	HTTPReadTimeout       time.Duration
	HTTPWriteTimeout      time.Duration
	HTTPIdleTimeout       time.Duration
	ShutdownTimeout       time.Duration

	// Database
	DBHost     string
	DBPort     int
	DBUser     string
	DBPassword string
	DBName     string
	DBSSLMode  string

	// Redis
	RedisHost     string
	RedisPort     int
	RedisPassword string

	// RabbitMQ
	RabbitMQHost string
	RabbitMQPort int
	RabbitMQUser string
	RabbitMQPass string

	// S3 / Object Storage
	S3Endpoint  string
	S3Region    string
	S3Bucket    string
	S3AccessKey string
	S3SecretKey string

	// Webhooks
	ReceiptWebhookURL string

	// Logging
	LogTargets []LogTarget
}

func GetEnv(envKey string) (string, error) {
	val, exists := os.LookupEnv(envKey)
	if !exists {
		return "", fmt.Errorf("%s environment variable is required", envKey)
	}

	return val, nil
}

func requiredEnv(envKey string) (string, error) {
	val, err := GetEnv(envKey)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(val) == "" {
		return "", fmt.Errorf("%s environment variable cannot be empty", envKey)
	}
	return val, nil
}

func optionalEnv(envKey, fallback string) string {
	val, exists := os.LookupEnv(envKey)
	if !exists || strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func parsePort(raw, envKey string) (int, error) {
	port, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("%s must be an integer between 1 and 65535", envKey)
	}
	return port, nil
}

func portEnv(envKey string) (int, error) {
	raw, err := requiredEnv(envKey)
	if err != nil {
		return 0, err
	}
	return parsePort(raw, envKey)
}

func durationEnv(envKey string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(optionalEnv(envKey, ""))
	if raw == "" {
		return fallback, nil
	}
	duration, err := time.ParseDuration(raw)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("%s must be a positive duration", envKey)
	}
	return duration, nil
}

func sslModeEnv() (string, error) {
	mode := strings.TrimSpace(optionalEnv("DB_SSLMODE", "disable"))
	switch mode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return mode, nil
	default:
		return "", fmt.Errorf("DB_SSLMODE has unsupported value %q", mode)
	}
}

// Load reads the .env file and environment variables
// into the Config struct.
func Load() (*Config, error) {
	// .env is optional; environment variables may be provided directly by the
	// operating system or deployment environment.
	_ = godotenv.Load()

	appEnv, err := requiredEnv("APP_ENV")
	if err != nil {
		return nil, err
	}

	appPort, err := portEnv("APP_PORT")
	if err != nil {
		return nil, err
	}

	enableDevEndpoints, err := parseEnableDevEndpoints(os.Getenv("ENABLE_DEV_ENDPOINTS"))
	if err != nil {
		return nil, err
	}
	if err := validateDevEndpoints(appEnv, enableDevEndpoints); err != nil {
		return nil, err
	}

	// Database
	dbHost, err := requiredEnv("DB_HOST")
	if err != nil {
		return nil, err
	}

	dbPort, err := portEnv("DB_PORT")
	if err != nil {
		return nil, err
	}

	dbUser, err := requiredEnv("DB_USER")
	if err != nil {
		return nil, err
	}

	dbPassword, err := GetEnv("DB_PASSWORD")
	if err != nil {
		return nil, err
	}

	dbName, err := requiredEnv("DB_NAME")
	if err != nil {
		return nil, err
	}

	// Redis
	redisHost, err := requiredEnv("REDIS_HOST")
	if err != nil {
		return nil, err
	}

	redisPort, err := portEnv("REDIS_PORT")
	if err != nil {
		return nil, err
	}

	redisPassword, err := GetEnv("REDIS_PASSWORD")
	if err != nil {
		return nil, err
	}

	// RabbitMQ
	rabbitMQHost, err := requiredEnv("RABBITMQ_HOST")
	if err != nil {
		return nil, err
	}

	rabbitMQPort, err := portEnv("RABBITMQ_PORT")
	if err != nil {
		return nil, err
	}

	rabbitMQUser, err := requiredEnv("RABBITMQ_USER")
	if err != nil {
		return nil, err
	}

	rabbitMQPass, err := GetEnv("RABBITMQ_PASSWORD")
	if err != nil {
		return nil, err
	}

	// S3 / Object Storage
	s3Endpoint := optionalEnv("S3_ENDPOINT", "")
	s3Region := optionalEnv("S3_REGION", "")
	s3Bucket := optionalEnv("S3_BUCKET", "")
	s3AccessKey := optionalEnv("S3_ACCESS_KEY", "")
	s3SecretKey := optionalEnv("S3_SECRET_KEY", "")

	// Webhooks
	receiptWebhookURL := optionalEnv("RECEIPT_WEBHOOK_URL", "")

	httpReadHeaderTimeout, err := durationEnv("HTTP_READ_HEADER_TIMEOUT", DefaultHTTPReadHeaderTimeout)
	if err != nil {
		return nil, err
	}
	httpReadTimeout, err := durationEnv("HTTP_READ_TIMEOUT", DefaultHTTPReadTimeout)
	if err != nil {
		return nil, err
	}
	httpWriteTimeout, err := durationEnv("HTTP_WRITE_TIMEOUT", DefaultHTTPWriteTimeout)
	if err != nil {
		return nil, err
	}
	httpIdleTimeout, err := durationEnv("HTTP_IDLE_TIMEOUT", DefaultHTTPIdleTimeout)
	if err != nil {
		return nil, err
	}
	shutdownTimeout, err := durationEnv("SHUTDOWN_TIMEOUT", DefaultShutdownTimeout)
	if err != nil {
		return nil, err
	}
	dbSSLMode, err := sslModeEnv()
	if err != nil {
		return nil, err
	}

	return &Config{
		AppEnv:                appEnv,
		AppPort:               appPort,
		EnableDevEndpoints:    enableDevEndpoints,
		HTTPReadHeaderTimeout: httpReadHeaderTimeout,
		HTTPReadTimeout:       httpReadTimeout,
		HTTPWriteTimeout:      httpWriteTimeout,
		HTTPIdleTimeout:       httpIdleTimeout,
		ShutdownTimeout:       shutdownTimeout,

		DBHost:     dbHost,
		DBPort:     dbPort,
		DBUser:     dbUser,
		DBPassword: dbPassword,
		DBName:     dbName,
		DBSSLMode:  dbSSLMode,

		RedisHost:     redisHost,
		RedisPort:     redisPort,
		RedisPassword: redisPassword,

		RabbitMQHost: rabbitMQHost,
		RabbitMQPort: rabbitMQPort,
		RabbitMQUser: rabbitMQUser,
		RabbitMQPass: rabbitMQPass,

		S3Endpoint:  s3Endpoint,
		S3Region:    s3Region,
		S3Bucket:    s3Bucket,
		S3AccessKey: s3AccessKey,
		S3SecretKey: s3SecretKey,

		ReceiptWebhookURL: receiptWebhookURL,
	}, nil
}

func parseEnableDevEndpoints(raw string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, nil
	}
	enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
	if err != nil {
		return false, fmt.Errorf("ENABLE_DEV_ENDPOINTS must be a boolean: %w", err)
	}
	return enabled, nil
}

func validateDevEndpoints(appEnv string, enabled bool) error {
	if enabled && strings.EqualFold(strings.TrimSpace(appEnv), "production") {
		return fmt.Errorf("ENABLE_DEV_ENDPOINTS cannot be enabled when APP_ENV=production")
	}
	return nil
}
