package storage

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/thec1oud/billing/internal/config"
)

func TestPostgresDSNEncodesCredentialsAndDatabasePath(t *testing.T) {
	cfg := &config.Config{
		DBHost:     "::1",
		DBPort:     5432,
		DBUser:     "billing user",
		DBPassword: "p@ss:/%word",
		DBName:     "billing/db",
		DBSSLMode:  "verify-full",
	}

	parsed, err := url.Parse(PostgresDSN(cfg))
	if err != nil {
		t.Fatalf("parse DSN: %v", err)
	}
	password, ok := parsed.User.Password()
	user := parsed.User.Username()
	if !ok || user != cfg.DBUser || password != cfg.DBPassword {
		t.Fatalf("parsed credentials = (%q, %q, %t), want (%q, %q, true)",
			user, password, ok, cfg.DBUser, cfg.DBPassword)
	}
	if parsed.Hostname() != cfg.DBHost || parsed.Port() != "5432" {
		t.Errorf("parsed host = %q:%q, want %q:5432", parsed.Hostname(), parsed.Port(), cfg.DBHost)
	}
	if parsed.EscapedPath() != "/billing%2Fdb" {
		t.Errorf("escaped database path = %q, want /billing%%2Fdb", parsed.EscapedPath())
	}
	if got := parsed.Query().Get("sslmode"); got != "verify-full" {
		t.Errorf("sslmode = %q, want verify-full", got)
	}
	pgxConfig, err := pgx.ParseConfig(PostgresDSN(cfg))
	if err != nil {
		t.Fatalf("pgx rejected generated DSN: %v", err)
	}
	if pgxConfig.User != cfg.DBUser || pgxConfig.Password != cfg.DBPassword || pgxConfig.Database != cfg.DBName {
		t.Error("pgx did not parse the generated credentials and database name correctly")
	}
}

func TestRabbitMQURIEncodesCredentials(t *testing.T) {
	cfg := &config.Config{
		RabbitMQHost: "localhost",
		RabbitMQPort: 5672,
		RabbitMQUser: "billing user",
		RabbitMQPass: "p@ss:/%word",
	}

	parsed, err := url.Parse(rabbitMQURI(cfg))
	if err != nil {
		t.Fatalf("parse URI: %v", err)
	}
	password, ok := parsed.User.Password()
	user := parsed.User.Username()
	if !ok || user != cfg.RabbitMQUser || password != cfg.RabbitMQPass {
		t.Fatalf("parsed credentials = (%q, %q, %t), want (%q, %q, true)",
			user, password, ok, cfg.RabbitMQUser, cfg.RabbitMQPass)
	}
	if parsed.Host != "localhost:5672" {
		t.Errorf("host = %q, want localhost:5672", parsed.Host)
	}
}
