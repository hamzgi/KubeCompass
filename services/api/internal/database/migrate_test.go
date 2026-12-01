package database_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

// TEST_DATABASE_URL must point to a fresh, disposable database.
func TestMigrationIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a fresh disposable PostgreSQL database")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- database.Migrate(ctx, db, migrations.Files) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent migration: %v", err)
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM kubecompass_schema_migrations`).Scan(&count); err != nil || count != 5 {
		t.Fatalf("history count=%d err=%v", count, err)
	}
	original, err := migrations.Files.ReadFile("0001_identity_and_workspaces.sql")
	if err != nil {
		t.Fatal(err)
	}
	second, err := migrations.Files.ReadFile("0002_auth_sessions.sql")
	if err != nil {
		t.Fatal(err)
	}
	third, err := migrations.Files.ReadFile("0003_agent_enrollment.sql")
	if err != nil {
		t.Fatal(err)
	}
	fourth, err := migrations.Files.ReadFile("0004_agent_summaries.sql")
	if err != nil {
		t.Fatal(err)
	}
	fifth, err := migrations.Files.ReadFile("0005_agent_documents.sql")
	if err != nil {
		t.Fatal(err)
	}
	changed := fstest.MapFS{"0001_identity_and_workspaces.sql": &fstest.MapFile{Data: append(append([]byte{}, original...), []byte("\n-- modified")...)}, "0002_auth_sessions.sql": &fstest.MapFile{Data: second}, "0003_agent_enrollment.sql": &fstest.MapFile{Data: third}, "0004_agent_summaries.sql": &fstest.MapFile{Data: fourth}, "0005_agent_documents.sql": &fstest.MapFile{Data: fifth}}
	if err := database.Migrate(ctx, db, changed); err == nil {
		t.Fatal("modified migration accepted")
	}
	failing := fstest.MapFS{
		"0001_identity_and_workspaces.sql": &fstest.MapFile{Data: original},
		"0002_auth_sessions.sql":           &fstest.MapFile{Data: second},
		"0003_agent_enrollment.sql":        &fstest.MapFile{Data: third},
		"0004_agent_summaries.sql":         &fstest.MapFile{Data: fourth},
		"0005_agent_documents.sql":         &fstest.MapFile{Data: fifth},
		"0006_failure.sql":                 &fstest.MapFile{Data: []byte("CREATE TABLE rollback_probe (id int); SELECT nonexistent_kubecompass_function();")},
	}
	if err := database.Migrate(ctx, db, failing); err == nil {
		t.Fatal("invalid migration succeeded")
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('rollback_probe') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatalf("failed migration was not rolled back: exists=%v err=%v", exists, err)
	}
}
