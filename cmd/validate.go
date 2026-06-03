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

var validateCmd = &cobra.Command{
	Use:   "validate",
	Short: "Validate migration files and database state",
	Long: `Check for issues in migration files and the database tracking table.

Checks performed:
  - Dirty state: any migration in 'failed' state (blocks up/down)
  - Missing .down.sql files (warning)
  - Applied migrations with checksum mismatch (file was modified after apply)
  - Applied migrations with no corresponding file on disk
  - Out-of-order pending migrations`,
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

		rows, err := db.Query(
			`SELECT version, name, state, checksum_up, checksum_down FROM schema_migrations ORDER BY version ASC`)
		if err != nil {
			return err
		}
		defer rows.Close()

		type appliedRow struct {
			version      string
			name         string
			state        string
			checksumUp   string
			checksumDown string
		}
		appliedMap := make(map[string]appliedRow)
		var applied []appliedRow
		for rows.Next() {
			var r appliedRow
			if err := rows.Scan(&r.version, &r.name, &r.state, &r.checksumUp, &r.checksumDown); err != nil {
				return err
			}
			appliedMap[r.version] = r
			applied = append(applied, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}

		type issue struct {
			level   string // "ERROR" or "WARN"
			message string
		}
		var issues []issue

		// 1. Dirty state.
		for _, a := range applied {
			if a.state == "failed" {
				issues = append(issues, issue{"ERROR",
					fmt.Sprintf("dirty state: migration %s_%s is in 'failed' state — must be resolved manually", a.version, a.name)})
			}
		}

		// 2. Out-of-order pending migrations.
		if len(applied) > 0 {
			maxApplied := applied[len(applied)-1].version
			for _, f := range files {
				if _, ok := appliedMap[f.Version]; !ok && f.Version < maxApplied {
					issues = append(issues, issue{"ERROR",
						fmt.Sprintf("out-of-order: %s is pending but older than latest applied (%s)", f.FullName(), maxApplied)})
				}
			}
		}

		// 3. Missing .down.sql, checksum mismatches.
		fileMap := make(map[string]migrator.MigrationFile, len(files))
		for _, f := range files {
			fileMap[f.Version] = f

			if f.DownPath == "" {
				issues = append(issues, issue{"WARN",
					fmt.Sprintf("missing .down.sql for %s (rollback not possible)", f.FullName())})
			}

			if a, ok := appliedMap[f.Version]; ok {
				upChecksum, err := f.ChecksumUp()
				if err == nil && upChecksum != a.checksumUp {
					issues = append(issues, issue{"WARN",
						fmt.Sprintf("checksum mismatch in %s — .up.sql was modified after being applied", f.FullName())})
				}
				if f.DownPath != "" {
					downChecksum, err := f.ChecksumDown()
					if err == nil && downChecksum != a.checksumDown {
						issues = append(issues, issue{"WARN",
							fmt.Sprintf("checksum mismatch in %s — .down.sql was modified after being applied", f.FullName())})
					}
				}
			}
		}

		// 4. Applied in DB but no file on disk.
		for _, a := range applied {
			if _, ok := fileMap[a.version]; !ok {
				issues = append(issues, issue{"WARN",
					fmt.Sprintf("orphan record: %s_%s is in schema_migrations but no file exists on disk", a.version, a.name)})
			}
		}

		if len(issues) == 0 {
			fmt.Printf("✓ All %d migration(s) are valid.\n", len(files))
			return nil
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "LEVEL\tISSUE")
		fmt.Fprintln(w, strings.Repeat("-", 80))
		hasError := false
		for _, iss := range issues {
			prefix := "⚠️ "
			if iss.level == "ERROR" {
				prefix = "❌"
				hasError = true
			}
			fmt.Fprintf(w, "%s %s\t%s\n", prefix, iss.level, iss.message)
		}
		w.Flush()

		errorCount := 0
		for _, iss := range issues {
			if iss.level == "ERROR" {
				errorCount++
			}
		}

		if hasError {
			return fmt.Errorf("\nvalidation failed with %d error(s)", errorCount)
		}
		fmt.Printf("\nvalidation passed with %d warning(s)\n", len(issues))
		return nil
	},
}

func init() {
	rootCmd.AddCommand(validateCmd)
}
