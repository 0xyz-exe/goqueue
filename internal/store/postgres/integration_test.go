package postgres

import (
	"os"
	"testing"
)

func integrationDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("GOQUEUE_TEST_DATABASE_URL")
	if dsn == "" {
		if os.Getenv("GOQUEUE_REQUIRE_INTEGRATION") == "1" {
			t.Fatal("GOQUEUE_REQUIRE_INTEGRATION=1 requires GOQUEUE_TEST_DATABASE_URL")
		}
		t.Skip("PostgreSQL integration test requires GOQUEUE_TEST_DATABASE_URL")
	}
	return dsn
}
