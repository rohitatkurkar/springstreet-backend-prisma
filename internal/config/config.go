// Package config loads and validates application configuration from environment
// variables (and an optional .env file during local development).
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all runtime configuration for the application.
type Config struct {
	DB     DatabaseConfig
	Server ServerConfig
	ETL    ETLConfig
	Env    string
	LogLevel string
}

// DatabaseConfig holds PostgreSQL connection parameters.
type DatabaseConfig struct {
	Host         string
	Port         int
	User         string
	Password     string
	Name         string
	SSLMode      string
	MaxOpenConns int
	MaxIdleConns int
}

// DSN returns the pgx-compatible connection string.
func (d DatabaseConfig) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		d.Host, d.Port, d.User, d.Password, d.Name, d.SSLMode,
	)
}

// ServerConfig holds HTTP server parameters.
type ServerConfig struct {
	Port int
}

// ETLConfig holds parameters for the data-ingestion pipeline.
type ETLConfig struct {
	CronSchedule   string
	FetchTimeout   time.Duration
	HoldingsLimit  int
	YahooBaseURL   string
}

// Load reads configuration from the environment (with .env fallback).
func Load() (*Config, error) {
	// In production the .env file won't exist; silence the error.
	_ = godotenv.Load()

	cfg := &Config{
		Env:      getEnv("ENV", "development"),
		LogLevel: getEnv("LOG_LEVEL", "info"),
		DB: DatabaseConfig{
			Host:         getEnv("DB_HOST", "localhost"),
			Port:         getEnvInt("DB_PORT", 5432),
			User:         getEnv("DB_USER", "prisma"),
			Password:     getEnv("DB_PASSWORD", "prisma_secret"),
			Name:         getEnv("DB_NAME", "prismadb"),
			SSLMode:      getEnv("DB_SSLMODE", "disable"),
			MaxOpenConns: getEnvInt("DB_MAX_OPEN_CONNS", 10),
			MaxIdleConns: getEnvInt("DB_MAX_IDLE_CONNS", 5),
		},
		Server: ServerConfig{
			Port: getEnvInt("SERVER_PORT", 8080),
		},
		ETL: ETLConfig{
			CronSchedule:  getEnv("CRON_SCHEDULE", "0 6 * * *"),
			FetchTimeout:  time.Duration(getEnvInt("FETCH_TIMEOUT_SECS", 30)) * time.Second,
			HoldingsLimit: getEnvInt("HOLDINGS_LIMIT", 50),
			YahooBaseURL:  getEnv("YAHOO_BASE_URL", "https://query1.finance.yahoo.com"),
		},
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) validate() error {
	if c.DB.Password == "" {
		return fmt.Errorf("DB_PASSWORD must be set")
	}
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("SERVER_PORT must be between 1 and 65535")
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
