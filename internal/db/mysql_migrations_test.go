package db

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// TestMySQLMigrationsAvoidUnsupportedDDL guards against SQL syntax that MySQL
// rejects but SQLite accepts. Docker stack QA previously failed on 0008
// (TEXT DEFAULT) and 0011 (TEXT PRIMARY KEY / UNIQUE INDEX IF NOT EXISTS).
func TestMySQLMigrationsAvoidUnsupportedDDL(t *testing.T) {
	checks := []struct {
		name string
		re   *regexp.Regexp
	}{
		{"TEXT column with DEFAULT", regexp.MustCompile(`(?i)\b(TINYTEXT|TEXT|MEDIUMTEXT|LONGTEXT)\b[^,;\n]*\bDEFAULT\b`)},
		{"TEXT column as PRIMARY KEY", regexp.MustCompile(`(?i)\b(TINYTEXT|TEXT|MEDIUMTEXT|LONGTEXT)\b[^,;\n]*\bPRIMARY\s+KEY\b`)},
		{"TEXT column as UNIQUE", regexp.MustCompile(`(?i)\b(TINYTEXT|TEXT|MEDIUMTEXT|LONGTEXT)\b[^,;\n]*\bUNIQUE\b`)},
		{"CREATE INDEX IF NOT EXISTS", regexp.MustCompile(`(?i)\bCREATE\s+(UNIQUE\s+)?INDEX\s+IF\s+NOT\s+EXISTS\b`)},
	}
	entries, err := fs.Glob(migrationFS, "migrations/mysql/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no mysql migrations found")
	}
	for _, name := range entries {
		raw, err := migrationFS.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
			t.Errorf("%s starts with a UTF-8 BOM; MySQL/PostgreSQL reject it as syntax noise", name)
		}
		for _, check := range checks {
			if m := check.re.FindString(string(raw)); m != "" {
				t.Errorf("%s uses unsupported MySQL DDL (%s): %s", name, check.name, strings.TrimSpace(m))
			}
		}
	}
}
