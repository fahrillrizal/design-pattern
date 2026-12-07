package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := `
# comment
DATABASE_URL=postgres://localhost/test
export PORT="9090"
QUOTED='single'
INVALID_LINE
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PORT", "8080") // existing env wins
	if err := loadEnv(path); err != nil {
		t.Fatalf("loadEnv: %v", err)
	}

	if got := os.Getenv("DATABASE_URL"); got != "postgres://localhost/test" {
		t.Fatalf("DATABASE_URL = %q", got)
	}
	if got := os.Getenv("PORT"); got != "8080" {
		t.Fatalf("PORT = %q, want existing value 8080", got)
	}
	if got := os.Getenv("QUOTED"); got != "single" {
		t.Fatalf("QUOTED = %q", got)
	}
}

func TestLoadEnvMissingFile(t *testing.T) {
	if err := loadEnv(filepath.Join(t.TempDir(), "nope.env")); err != nil {
		t.Fatalf("missing file must not error, got %v", err)
	}
}
