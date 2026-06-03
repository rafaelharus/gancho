package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	flagDSN     string
	flagDir     string
	flagSSLCA   string
	flagSSLCert string
	flagSSLKey  string
)

var rootCmd = &cobra.Command{
	Use:   "migrate",
	Short: "MySQL migration manager",
	Long: `gancho — a MySQL migration CLI tool.

Manages versioned SQL migrations using .up.sql / .down.sql file pairs.
Migration files are read from the configured directory (default: ./data/migrations).

Connection is configured via MYSQL_DSN environment variable or --dsn flag.

File naming convention:
  {YYYYMMDDHHmmss}_{snake_case_name}.up.sql
  {YYYYMMDDHHmmss}_{snake_case_name}.down.sql

Example:
  migrate new create_users
  migrate status
  migrate up
  migrate down`,
}

// Execute runs the root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringVar(&flagDSN, "dsn", "",
		"MySQL DSN (overrides MYSQL_DSN env var)")
	rootCmd.PersistentFlags().StringVar(&flagDir, "dir", "",
		"Migrations directory (overrides MIGRATIONS_DIR env var, default: ./data/migrations)")
	rootCmd.PersistentFlags().StringVar(&flagSSLCA, "ssl-ca", "",
		"Path to SSL CA certificate (overrides DB_SSL_SERVER_CA env var)")
	rootCmd.PersistentFlags().StringVar(&flagSSLCert, "ssl-cert", "",
		"Path to SSL client certificate (overrides DB_SSL_CLIENT_CERT env var)")
	rootCmd.PersistentFlags().StringVar(&flagSSLKey, "ssl-key", "",
		"Path to SSL client key (overrides DB_SSL_CLIENT_KEY env var)")
}
