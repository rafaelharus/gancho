package config

import (
	"fmt"
	"os"
)

// Config holds all runtime configuration for the migration tool.
type Config struct {
	DSN           string
	MigrationsDir string
	SSLServerCA   string
	SSLClientCert string
	SSLClientKey  string
}

// Overrides allows CLI flags to override environment variables.
type Overrides struct {
	DSN           string
	MigrationsDir string
	SSLServerCA   string
	SSLClientCert string
	SSLClientKey  string
}

// Load builds a Config from environment variables, applying any CLI flag overrides.
func Load(o Overrides) *Config {
	return &Config{
		DSN:           firstNonEmpty(o.DSN, os.Getenv("MYSQL_DSN")),
		MigrationsDir: firstNonEmpty(o.MigrationsDir, os.Getenv("MIGRATIONS_DIR"), "./data/migrations"),
		SSLServerCA:   firstNonEmpty(o.SSLServerCA, os.Getenv("DB_SSL_SERVER_CA")),
		SSLClientCert: firstNonEmpty(o.SSLClientCert, os.Getenv("DB_SSL_CLIENT_CERT")),
		SSLClientKey:  firstNonEmpty(o.SSLClientKey, os.Getenv("DB_SSL_CLIENT_KEY")),
	}
}

// LoadWithDSN builds a Config and returns an error if no DSN is configured.
func LoadWithDSN(o Overrides) (*Config, error) {
	cfg := Load(o)
	if cfg.DSN == "" {
		return nil, fmt.Errorf("database DSN is required: set MYSQL_DSN env var or use --dsn flag")
	}
	return cfg, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
