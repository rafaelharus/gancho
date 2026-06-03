package cmd

import (
	"fmt"
	"strconv"

	"github.com/rafaelharus/gancho/internal/config"
	"github.com/rafaelharus/gancho/internal/migrator"
	"github.com/spf13/cobra"
)

var upCmd = &cobra.Command{
	Use:   "up [N]",
	Short: "Apply pending migrations",
	Long: `Apply pending migrations in ascending version order.

Optionally provide N to apply only the next N pending migrations.
Defaults to applying all pending migrations.

Example:
  migrate up        # apply all pending
  migrate up 1      # apply only the next pending migration`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		n := 0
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

		count, err := m.Up(files, applied, n)
		if err != nil {
			return err
		}

		if count == 0 {
			fmt.Println("No pending migrations.")
		} else {
			fmt.Printf("\n✓ Applied %d migration(s).\n", count)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(upCmd)
}
