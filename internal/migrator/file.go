package migrator

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MigrationFile represents a pair of .up.sql / .down.sql files on disk.
type MigrationFile struct {
	Version  string // 14-digit timestamp prefix, e.g. "20240115120000"
	Name     string // snake_case description, e.g. "create_users"
	UpPath   string
	DownPath string // empty if no .down.sql exists
}

// FullName returns "{version}_{name}" for display purposes.
func (m *MigrationFile) FullName() string {
	return m.Version + "_" + m.Name
}

// UpContent reads the .up.sql file contents.
func (m *MigrationFile) UpContent() ([]byte, error) {
	return os.ReadFile(m.UpPath)
}

// DownContent reads the .down.sql file contents, returning nil if no down file exists.
func (m *MigrationFile) DownContent() ([]byte, error) {
	if m.DownPath == "" {
		return nil, nil
	}
	return os.ReadFile(m.DownPath)
}

// ChecksumUp returns the SHA-256 hex digest of the .up.sql content.
func (m *MigrationFile) ChecksumUp() (string, error) {
	content, err := m.UpContent()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return fmt.Sprintf("%x", sum), nil
}

// ChecksumDown returns the SHA-256 hex digest of the .down.sql content, or "" if no down file.
func (m *MigrationFile) ChecksumDown() (string, error) {
	content, err := m.DownContent()
	if err != nil {
		return "", err
	}
	if content == nil {
		return "", nil
	}
	sum := sha256.Sum256(content)
	return fmt.Sprintf("%x", sum), nil
}

// ScanDirectory reads all migration file pairs from dir, sorted by version ascending.
// Returns an error on duplicate versions or malformed filenames.
func ScanDirectory(dir string) ([]MigrationFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading migrations directory %q: %w", dir, err)
	}

	upFiles := make(map[string]string)   // key (version_name) -> path
	downFiles := make(map[string]string) // key (version_name) -> path

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fname := e.Name()
		switch {
		case strings.HasSuffix(fname, ".up.sql"):
			key := strings.TrimSuffix(fname, ".up.sql")
			upFiles[key] = filepath.Join(dir, fname)
		case strings.HasSuffix(fname, ".down.sql"):
			key := strings.TrimSuffix(fname, ".down.sql")
			downFiles[key] = filepath.Join(dir, fname)
		}
	}

	versionSeen := make(map[string]string) // version -> fullKey (for dup detection)

	var migrations []MigrationFile
	for key, upPath := range upFiles {
		parts := strings.SplitN(key, "_", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf(
				"invalid migration filename %q: expected format {14-digit-timestamp}_{name}.up.sql", key,
			)
		}

		version, name := parts[0], parts[1]
		if len(version) != 14 {
			return nil, fmt.Errorf(
				"invalid version %q in %q: must be a 14-digit timestamp (YYYYMMDDHHmmss)", version, key,
			)
		}
		if existing, dup := versionSeen[version]; dup {
			return nil, fmt.Errorf(
				"duplicate migration version %s found in %q and %q", version, existing, key,
			)
		}
		versionSeen[version] = key

		migrations = append(migrations, MigrationFile{
			Version:  version,
			Name:     name,
			UpPath:   upPath,
			DownPath: downFiles[key],
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})

	return migrations, nil
}

// GenerateVersion returns a unique 14-digit timestamp for a new migration file.
// If a file with the same second already exists in dir, it increments until unique.
func GenerateVersion(dir string) string {
	existing := existingVersions(dir)

	ts := time.Now()
	version := ts.Format("20060102150405")
	for existing[version] {
		ts = ts.Add(time.Second)
		version = ts.Format("20060102150405")
	}
	return version
}

func existingVersions(dir string) map[string]bool {
	seen := make(map[string]bool)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return seen
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".up.sql") {
			parts := strings.SplitN(e.Name(), "_", 2)
			if len(parts) == 2 && len(parts[0]) == 14 {
				seen[parts[0]] = true
			}
		}
	}
	return seen
}
