package cmd

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/rafaelharus/gancho/internal/config"
	"github.com/rafaelharus/gancho/internal/migrator"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show migration status",
	Long:  `Display all migrations with their current status (applied or pending).`,
	RunE: func(cmd *cobra.Command, args []string) error {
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

		if err := migrator.EnsureMigrationsTable(db); err != nil {
			return fmt.Errorf("ensuring migrations table: %w", err)
		}

		// Build applied lookup without locking (read-only operation).
		rows, err := db.Query(
			`SELECT version, name, state, applied_at FROM schema_migrations ORDER BY version ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()

		type row struct {
			version   string
			name      string
			state     string
			appliedAt string
		}
		applied := make(map[string]row)
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.version, &r.name, &r.state, &r.appliedAt); err != nil {
				return err
			}
			applied[r.version] = r
		}
		if err := rows.Err(); err != nil {
			return err
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "VERSION\tNAME\tSTATUS\tAPPLIED AT")
		fmt.Fprintln(w, strings.Repeat("-", 80))

		pendingCount := 0
		for _, f := range files {
			if r, ok := applied[f.Version]; ok {
				status := "✅ " + r.state
				if r.state == "failed" {
					status = "❌ " + r.state
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", f.Version, f.Name, status, r.appliedAt)
			} else {
				fmt.Fprintf(w, "%s\t%s\t⏳ pending\t-\n", f.Version, f.Name)
				pendingCount++
			}
		}

		// Show DB rows with no matching file (stale entries).
		for version, r := range applied {
			found := false
			for _, f := range files {
				if f.Version == version {
					found = true
					break
				}
			}
			if !found {
				fmt.Fprintf(w, "%s\t%s\t⚠️  applied (no file)\t%s\n", r.version, r.name, r.appliedAt)
			}
		}

		w.Flush()
		fmt.Printf("\n%d pending, %d applied\n", pendingCount, len(applied))
		return nil
	},
}

func init() {
	rootCmd.AddCommand(statusCmd)
}
