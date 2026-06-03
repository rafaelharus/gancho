package migrator

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"fmt"
	"os"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/rafaelharus/gancho/internal/config"
)

const (
	advisoryLockName    = "go_db_mysql_migrate"
	advisoryLockTimeout = 30 // seconds
)

// Connect opens and verifies a MySQL connection using the provided config.
// It sets MultiStatements=true so migration files with multiple statements work correctly.
func Connect(cfg *config.Config) (*sql.DB, error) {
	dsn, err := buildDSN(cfg)
	if err != nil {
		return nil, fmt.Errorf("building DSN: %w", err)
	}

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening DB connection: %w", err)
	}

	// Retry ping to handle K8s startup race conditions.
	var pingErr error
	for attempt := 1; attempt <= 3; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		pingErr = db.PingContext(ctx)
		cancel()
		if pingErr == nil {
			return db, nil
		}
		if attempt < 3 {
			fmt.Fprintf(os.Stderr, "⏳ waiting for database (attempt %d/3)...\n", attempt)
			time.Sleep(2 * time.Second)
		}
	}

	db.Close()
	return nil, fmt.Errorf("connecting to database: %w", pingErr)
}

func buildDSN(cfg *config.Config) (string, error) {
	parsed, err := mysql.ParseDSN(cfg.DSN)
	if err != nil {
		return "", fmt.Errorf("invalid DSN format: %w", err)
	}

	// Required for migration files that contain multiple SQL statements.
	parsed.MultiStatements = true
	parsed.ParseTime = true

	if cfg.SSLServerCA != "" || cfg.SSLClientCert != "" {
		tlsCfg, err := buildTLSConfig(cfg)
		if err != nil {
			return "", fmt.Errorf("configuring TLS: %w", err)
		}
		const tlsName = "go-db-migrate-tls"
		if err := mysql.RegisterTLSConfig(tlsName, tlsCfg); err != nil {
			return "", fmt.Errorf("registering TLS config: %w", err)
		}
		parsed.TLSConfig = tlsName
	}

	return parsed.FormatDSN(), nil
}

func buildTLSConfig(cfg *config.Config) (*tls.Config, error) {
	tlsCfg := &tls.Config{}

	if cfg.SSLServerCA != "" {
		pool := x509.NewCertPool()
		pem, err := os.ReadFile(cfg.SSLServerCA)
		if err != nil {
			return nil, fmt.Errorf("reading CA cert %q: %w", cfg.SSLServerCA, err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("failed to parse CA cert from %q", cfg.SSLServerCA)
		}
		tlsCfg.RootCAs = pool
	}

	if cfg.SSLClientCert != "" && cfg.SSLClientKey != "" {
		cert, err := tls.LoadX509KeyPair(cfg.SSLClientCert, cfg.SSLClientKey)
		if err != nil {
			return nil, fmt.Errorf("loading client cert/key: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}

	return tlsCfg, nil
}

// EnsureMigrationsTable creates the schema_migrations tracking table if it does not exist.
func EnsureMigrationsTable(db *sql.DB) error {
	_, err := db.ExecContext(context.Background(), `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			id            BIGINT       NOT NULL AUTO_INCREMENT,
			version       VARCHAR(20)  NOT NULL,
			name          VARCHAR(255) NOT NULL,
			state         VARCHAR(20)  NOT NULL DEFAULT 'applied',
			applied_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
			checksum_up   VARCHAR(64)  NOT NULL,
			checksum_down VARCHAR(64)  NOT NULL DEFAULT '',
			PRIMARY KEY (id),
			UNIQUE KEY uq_version (version)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`)
	return err
}

// AcquireAdvisoryLock acquires a MySQL advisory lock on the given connection.
// The lock MUST be held on the same dedicated connection for the entire session.
func AcquireAdvisoryLock(conn *sql.Conn) error {
	var result sql.NullInt64
	err := conn.QueryRowContext(
		context.Background(),
		fmt.Sprintf("SELECT GET_LOCK('%s', %d)", advisoryLockName, advisoryLockTimeout),
	).Scan(&result)
	if err != nil {
		return fmt.Errorf("acquiring advisory lock: %w", err)
	}
	if !result.Valid || result.Int64 != 1 {
		return fmt.Errorf(
			"could not acquire migration lock (another migration may be running); tried waiting %ds",
			advisoryLockTimeout,
		)
	}
	return nil
}

// ReleaseAdvisoryLock releases the advisory lock on the given connection.
func ReleaseAdvisoryLock(conn *sql.Conn) {
	conn.ExecContext(
		context.Background(),
		fmt.Sprintf("SELECT RELEASE_LOCK('%s')", advisoryLockName),
	)
}
