package app

import (
	"context"
	"os"
	"testing"
)

// Test against the real servers from docker-compose.yml.
func TestConnectionToRealServers(t *testing.T) {
	if os.Getenv("ROWLARK_DB_TESTS") == "" {
		t.Skip("set ROWLARK_DB_TESTS=1")
	}
	for engine, port := range map[string]string{"PostgreSQL": "54316", "MySQL": "33080"} {
		f := Form{Engine: engine, Host: "127.0.0.1", Port: port, User: "rowlark", Password: "rowlark", Database: "rowlark_test"}
		if err := New().Test(context.Background(), "", f); err != nil {
			t.Error(engine, err)
		}
	}
}
