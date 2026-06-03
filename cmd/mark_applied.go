package cmd

import (
	"fmt"

	"github.com/rafaelharus/gancho/internal/config"
	"github.com/rafaelharus/gancho/internal/migrator"
	"github.com/spf13/cobra"
)

var markAppliedCmd = &cobra.Command{
	Use:   "mark-applied <version>",
	Short: "Mark a migration as applied without executing its SQL",
	Long: `Mark a migration as applied in schema_migrations without running its SQL.

Used to baseline migrations that were already applied manually to the database.
The version argument is the 14-digit timestamp from the migration filename.

Example:
  migrate mark-applied 20250327000001`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		version := args[0]
		if len(version) != 14 {
			return fmt.Errorf("version must be a 14-digit timestamp (YYYYMMDDHHmmss), got %q", version)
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

		var target *migrator.MigrationFile
		for i, f := range files {
			if f.Version == version {
				target = &files[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("no migration file found with version %s in %s", version, cfg.MigrationsDir)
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

		if err := m.MarkApplied(*target); err != nil {
			return err
		}

		fmt.Printf("✓ Marked %s as applied.\n", target.FullName())
		return nil
	},
}

func init() {
	rootCmd.AddCommand(markAppliedCmd)
}
