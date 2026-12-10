package config

import (
	"os"
	"testing"
	"time"
)

func TestGetEnvDistinguishesUnsetFromEmpty(t *testing.T) {
	const key = "BILLING_CONFIG_EMPTY_TEST"
	t.Setenv(key, "")

	value, err := GetEnv(key)
	if err != nil {
		t.Fatalf("GetEnv() returned error for an explicitly empty value: %v", err)
	}
	if value != "" {
		t.Fatalf("GetEnv() = %q, want empty value", value)
	}
	if _, err := requiredEnv(key); err == nil {
		t.Fatal("requiredEnv() accepted an empty value")
	}

	const unsetKey = "BILLING_CONFIG_UNSET_TEST"
	oldValue, wasSet := os.LookupEnv(unsetKey)
	if err := os.Unsetenv(unsetKey); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if wasSet {
			_ = os.Setenv(unsetKey, oldValue)
		} else {
			_ = os.Unsetenv(unsetKey)
		}
	})
	if _, err := GetEnv(unsetKey); err == nil {
		t.Fatal("GetEnv() accepted an unset value")
	}
}

func TestParsePort(t *testing.T) {
	for _, test := range []struct {
		value string
		want  int
		ok    bool
	}{
		{value: "8080", want: 8080, ok: true},
		{value: " 5432 ", want: 5432, ok: true},
		{value: "0"},
		{value: "65536"},
		{value: "abc"},
	} {
		t.Run(test.value, func(t *testing.T) {
			port, err := parsePort(test.value, "TEST_PORT")
			if test.ok && (err != nil || port != test.want) {
				t.Fatalf("parsePort() = (%d, %v), want (%d, nil)", port, err, test.want)
			}
			if !test.ok && err == nil {
				t.Fatalf("parsePort(%q) unexpectedly succeeded", test.value)
			}
		})
	}
}

func TestDurationEnvDefaultsAndValidates(t *testing.T) {
	const key = "BILLING_CONFIG_TIMEOUT_TEST"
	t.Setenv(key, "")

	duration, err := durationEnv(key, 2*time.Second)
	if err != nil || duration != 2*time.Second {
		t.Fatalf("durationEnv() = (%v, %v), want (2s, nil)", duration, err)
	}

	t.Setenv(key, "3s")
	duration, err = durationEnv(key, 2*time.Second)
	if err != nil || duration != 3*time.Second {
		t.Fatalf("durationEnv() = (%v, %v), want (3s, nil)", duration, err)
	}

	t.Setenv(key, "0s")
	if _, err := durationEnv(key, 2*time.Second); err == nil {
		t.Fatal("durationEnv() accepted a non-positive value")
	}
}

func TestSSLModeConfiguration(t *testing.T) {
	const key = "DB_SSLMODE"
	t.Setenv(key, "")
	mode, err := sslModeEnv()
	if err != nil || mode != "disable" {
		t.Fatalf("sslModeEnv() = (%q, %v), want (disable, nil)", mode, err)
	}

	t.Setenv(key, "verify-full")
	mode, err = sslModeEnv()
	if err != nil || mode != "verify-full" {
		t.Fatalf("sslModeEnv() = (%q, %v), want (verify-full, nil)", mode, err)
	}

	t.Setenv(key, "unknown")
	if _, err := sslModeEnv(); err == nil {
		t.Fatal("sslModeEnv() accepted an unsupported mode")
	}
}

func TestLoadAllowsEmptyPasswordsAndParsesPorts(t *testing.T) {
	values := map[string]string{
		"APP_ENV":                  "test",
		"APP_PORT":                 "8080",
		"ENABLE_DEV_ENDPOINTS":     "false",
		"DB_HOST":                  "localhost",
		"DB_PORT":                  "5432",
		"DB_USER":                  "billing",
		"DB_PASSWORD":              "",
		"DB_NAME":                  "billing",
		"REDIS_HOST":               "localhost",
		"REDIS_PORT":               "6379",
		"REDIS_PASSWORD":           "",
		"RABBITMQ_HOST":            "localhost",
		"RABBITMQ_PORT":            "5672",
		"RABBITMQ_USER":            "billing",
		"RABBITMQ_PASSWORD":        "",
		"DB_SSLMODE":               "",
		"HTTP_READ_HEADER_TIMEOUT": "",
		"HTTP_READ_TIMEOUT":        "",
		"HTTP_WRITE_TIMEOUT":       "",
		"HTTP_IDLE_TIMEOUT":        "",
		"SHUTDOWN_TIMEOUT":         "",
	}
	for key, value := range values {
		t.Setenv(key, value)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.AppPort != 8080 || cfg.DBPort != 5432 || cfg.RedisPort != 6379 || cfg.RabbitMQPort != 5672 {
		t.Fatalf("ports were not parsed as integers: app=%d db=%d redis=%d rabbitmq=%d",
			cfg.AppPort, cfg.DBPort, cfg.RedisPort, cfg.RabbitMQPort)
	}
	if cfg.RedisPassword != "" {
		t.Fatalf("RedisPassword = %q, want empty password", cfg.RedisPassword)
	}
	if cfg.DBSSLMode != "disable" || cfg.ShutdownTimeout != DefaultShutdownTimeout {
		t.Fatalf("default configuration missing: sslmode=%q shutdown=%v", cfg.DBSSLMode, cfg.ShutdownTimeout)
	}
}

func TestDevEndpointsDefaultOff(t *testing.T) {
	enabled, err := parseEnableDevEndpoints("")
	if err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("development endpoints should be disabled by default")
	}
}

func TestDevEndpointsConfiguration(t *testing.T) {
	enabled, err := parseEnableDevEndpoints("true")
	if err != nil {
		t.Fatal(err)
	}
	if !enabled {
		t.Fatal("expected development endpoints to be enabled")
	}

	if _, err := parseEnableDevEndpoints("sometimes"); err == nil {
		t.Fatal("expected invalid boolean value to be rejected")
	}
}

func TestProductionRejectsDevEndpoints(t *testing.T) {
	if err := validateDevEndpoints("production", true); err == nil {
		t.Fatal("expected development endpoints to be rejected in production")
	}
	if err := validateDevEndpoints("development", true); err != nil {
		t.Fatalf("development environment should allow the opt-in: %v", err)
	}
}
