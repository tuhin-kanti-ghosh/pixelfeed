package config

import (
	"testing"
	"time"
)

var configEnv = []string{
	"APP_ENV", "BASE_URL", "LISTEN_ADDR", "DATABASE_URL", "MEDIA_DIR",
	"MAX_UPLOAD_BYTES", "SESSION_TTL", "LOG_LEVEL", "SIGNUPS_ENABLED",
}

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range configEnv {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppEnv != "development" {
		t.Fatalf("app env = %q", cfg.AppEnv)
	}
	if cfg.BaseURL != "http://localhost:8080" {
		t.Fatalf("base url = %q", cfg.BaseURL)
	}
	if cfg.ListenAddr != ":8080" {
		t.Fatalf("listen = %q", cfg.ListenAddr)
	}
	if cfg.MediaDir != "./data/media" {
		t.Fatalf("media dir = %q", cfg.MediaDir)
	}
	if cfg.MaxUploadBytes != 8<<20 {
		t.Fatalf("max upload = %d", cfg.MaxUploadBytes)
	}
	if cfg.SessionTTL != 720*time.Hour {
		t.Fatalf("ttl = %v", cfg.SessionTTL)
	}
	if cfg.LogLevel.String() != "INFO" {
		t.Fatalf("log level = %s", cfg.LogLevel)
	}
	if !cfg.SignupsEnabled {
		t.Fatal("signups should default on")
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "")

	if _, err := Load(); err == nil {
		t.Fatal("want error")
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	cases := map[string]map[string]string{
		"app env":            {"APP_ENV": "staging"},
		"base url":           {"BASE_URL": "not a url"},
		"base url scheme":    {"BASE_URL": "ftp://example.com"},
		"max upload":         {"MAX_UPLOAD_BYTES": "0"},
		"session ttl":        {"SESSION_TTL": "0s"},
		"log level":          {"LOG_LEVEL": "verbose"},
		"signups bool":       {"SIGNUPS_ENABLED": "sometimes"},
		"max upload not int": {"MAX_UPLOAD_BYTES": "lots"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			clearConfigEnv(t)
			t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
			for key, value := range env {
				t.Setenv(key, value)
			}
			if _, err := Load(); err == nil {
				t.Fatal("want error")
			}
		})
	}
}

func TestLoadProductionFlags(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
	t.Setenv("APP_ENV", "production")
	t.Setenv("SIGNUPS_ENABLED", "false")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("MAX_UPLOAD_BYTES", "1048576")
	t.Setenv("SESSION_TTL", "1h")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AppEnv != "production" || cfg.SignupsEnabled || cfg.MaxUploadBytes != 1<<20 || cfg.SessionTTL != time.Hour {
		t.Fatalf("unexpected config: %+v", cfg)
	}
}
