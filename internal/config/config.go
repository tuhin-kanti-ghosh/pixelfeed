package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	AppEnv         string
	BaseURL        string
	ListenAddr     string
	DatabaseURL    string
	MediaDir       string
	MaxUploadBytes int64
	SessionTTL     time.Duration
	LogLevel       slog.Level
	SignupsEnabled bool
}

func Load() (Config, error) {
	cfg := Config{
		AppEnv:      getenv("APP_ENV", "development"),
		BaseURL:     getenv("BASE_URL", "http://localhost:8080"),
		ListenAddr:  getenv("LISTEN_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		MediaDir:    getenv("MEDIA_DIR", "./data/media"),
	}

	var errs []error

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if cfg.AppEnv != "development" && cfg.AppEnv != "production" {
		errs = append(errs, fmt.Errorf("APP_ENV must be development or production, got %q", cfg.AppEnv))
	}
	if err := validateBaseURL(cfg.BaseURL); err != nil {
		errs = append(errs, err)
	}
	if cfg.ListenAddr == "" {
		errs = append(errs, errors.New("LISTEN_ADDR must not be empty"))
	}
	if cfg.MediaDir == "" {
		errs = append(errs, errors.New("MEDIA_DIR must not be empty"))
	}

	maxUpload, err := strconv.ParseInt(getenv("MAX_UPLOAD_BYTES", "8388608"), 10, 64)
	if err != nil || maxUpload <= 0 {
		errs = append(errs, fmt.Errorf("MAX_UPLOAD_BYTES must be a positive integer, got %q", getenv("MAX_UPLOAD_BYTES", "")))
	} else {
		cfg.MaxUploadBytes = maxUpload
	}

	ttl, err := time.ParseDuration(getenv("SESSION_TTL", "720h"))
	if err != nil || ttl <= 0 {
		errs = append(errs, fmt.Errorf("SESSION_TTL must be a positive duration, got %q", getenv("SESSION_TTL", "")))
	} else {
		cfg.SessionTTL = ttl
	}

	switch strings.ToLower(getenv("LOG_LEVEL", "info")) {
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "info":
		cfg.LogLevel = slog.LevelInfo
	case "warn":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", getenv("LOG_LEVEL", "")))
	}

	signups := getenv("SIGNUPS_ENABLED", "true")
	cfg.SignupsEnabled, err = strconv.ParseBool(signups)
	if err != nil {
		errs = append(errs, fmt.Errorf("SIGNUPS_ENABLED must be true or false, got %q", signups))
	}

	return cfg, errors.Join(errs...)
}

func getenv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func validateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("BASE_URL is not a valid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("BASE_URL must use http or https, got %q", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("BASE_URL must include a host")
	}
	return nil
}
