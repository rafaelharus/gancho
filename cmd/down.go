package cmd

import (
	"fmt"
	"strconv"

	"github.com/rafaelharus/gancho/internal/config"
	"github.com/rafaelharus/gancho/internal/migrator"
	"github.com/spf13/cobra"
)

var downCmd = &cobra.Command{
	Use:   "down [N]",
	Short: "Roll back applied migrations",
	Long: `Roll back applied migrations in descending version order.

Optionally provide N to roll back N migrations. Defaults to 1.

NOTE: Rollbacks are best-effort. Destructive DDL operations (DROP TABLE,
DROP COLUMN, etc.) and data migrations may not be safely reversible.
Always verify your .down.sql before running in production.

Example:
  migrate down      # roll back the last applied migration
  migrate down 3    # roll back the last 3 applied migrations`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		n := 1
		if len(args) == 1 {
			var err error
			n, err = strconv.Atoi(args[0])
			if err != nil || n <= 0 {
				return fmt.Errorf("N must be a positive integer, got %q", args[0])
			}
		}

		cfg, err := config.LoadWithDSN(config.Overrides{
			DSN:           flagDSN,
			MigrationsDir: flagDir,
			SSLServerCA:   flagSSLCA,
			SSLClientCert: flagSSLCert,
			SSLClientKey:  flagSSLKey,
		})
		if err != nil {
			return err
		}

		files, err := migrator.ScanDirectory(cfg.MigrationsDir)
		if err != nil {
			return err
		}

		db, err := migrator.Connect(cfg)
		if err != nil {
			return err
		}
		defer db.Close()

		m, err := migrator.New(db)
		if err != nil {
			return err
		}
		defer m.Close()

		applied, err := m.GetApplied()
		if err != nil {
			return err
		}

		count, err := m.Down(applied, files, n)
		if err != nil {
			return err
		}

		if count == 0 {
			fmt.Println("No applied migrations to roll back.")
		} else {
			fmt.Printf("\n✓ Rolled back %d migration(s).\n", count)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(downCmd)
}
