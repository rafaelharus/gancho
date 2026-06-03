package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/rafaelharus/gancho/internal/config"
	"github.com/rafaelharus/gancho/internal/migrator"
	"github.com/spf13/cobra"
)

var newCmd = &cobra.Command{
	Use:   "new <name>",
	Short: "Create a new migration file pair",
	Long: `Create a new timestamped .up.sql and .down.sql file pair.

The name argument should be a short description in snake_case.
Spaces are automatically converted to underscores.

Example:
  migrate new create_users
  migrate new "add email to users"`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg := config.Load(config.Overrides{
			MigrationsDir: flagDir,
		})

		name := sanitizeName(args[0])
		if name == "" {
			return fmt.Errorf("migration name must not be empty after sanitisation")
		}

		if err := os.MkdirAll(cfg.MigrationsDir, 0755); err != nil {
			return fmt.Errorf("creating migrations directory: %w", err)
		}

		version := migrator.GenerateVersion(cfg.MigrationsDir)
		base := version + "_" + name

		upFile := filepath.Join(cfg.MigrationsDir, base+".up.sql")
		downFile := filepath.Join(cfg.MigrationsDir, base+".down.sql")

		if err := os.WriteFile(upFile, []byte("-- "+base+".up.sql\n-- Write your forward migration SQL here\n"), 0644); err != nil {
			return fmt.Errorf("creating .up.sql: %w", err)
		}
		if err := os.WriteFile(downFile, []byte("-- "+base+".down.sql\n-- Write your rollback SQL here\n"), 0644); err != nil {
			os.Remove(upFile)
			return fmt.Errorf("creating .down.sql: %w", err)
		}

		fmt.Printf("✓ Created:\n  %s\n  %s\n", upFile, downFile)
		return nil
	},
}

func sanitizeName(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	// Keep only alphanumeric and underscores.
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		}
	}
	return strings.Trim(b.String(), "_")
}

func init() {
	rootCmd.AddCommand(newCmd)
}
