// Package testutil holds helpers shared by tests.
package testutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/joho/godotenv"
)

// RequireIntegration skips the test unless integration tests are explicitly enabled
// with LAB411_INTEGRATION=1 and every listed environment variable is set.
//
// Integration tests talk to real MongoDB, Redis and Proxmox and may create and delete
// records, so they never run by accident: plain `go test ./...` stays offline.
// Connection settings come from the environment or the repository's .env file.
func RequireIntegration(t *testing.T, envVars ...string) {
	t.Helper()
	if root := moduleRoot(); root != "" {
		_ = godotenv.Load(filepath.Join(root, ".env"))
	}
	if os.Getenv("LAB411_INTEGRATION") != "1" {
		t.Skip("integration test: set LAB411_INTEGRATION=1 to run")
	}
	for _, v := range envVars {
		if os.Getenv(v) == "" {
			t.Skipf("integration test: %s is not set", v)
		}
	}
}

func moduleRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
