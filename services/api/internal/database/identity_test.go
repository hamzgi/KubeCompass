package database_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

func TestIdentityAndWorkspaceIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a fresh disposable database")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := database.Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	subject := uuid.NewString()
	id := database.Identity{Provider: "github", Subject: subject, DisplayName: "학생"}
	type result struct {
		user    database.User
		created bool
		err     error
	}
	results := make(chan result, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			user, created, err := database.FindOrCreateUser(ctx, db, id)
			results <- result{user, created, err}
		}()
	}
	wg.Wait()
	close(results)
	var first uuid.UUID
	createdCount := 0
	for result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}
		if first == uuid.Nil {
			first = result.user.ID
		}
		if result.user.ID != first {
			t.Fatal("same identity created multiple users")
		}
		if result.created {
			createdCount++
		}
	}
	if createdCount != 1 {
		t.Fatalf("created %d users, want 1", createdCount)
	}
	workspaces, err := database.ListWorkspaces(ctx, db, first)
	if err != nil || len(workspaces) != 1 || workspaces[0].Role != "owner" {
		t.Fatalf("unexpected workspaces: %#v, %v", workspaces, err)
	}
	other, created, err := database.FindOrCreateUser(ctx, db, database.Identity{Provider: "google", Subject: subject, DisplayName: "학생"})
	if err != nil || !created || other.ID == first {
		t.Fatalf("distinct providers must not be merged: %v", err)
	}
	otherWorkspaces, err := database.ListWorkspaces(ctx, db, other.ID)
	if err != nil || len(otherWorkspaces) != 1 || otherWorkspaces[0].ID == workspaces[0].ID {
		t.Fatalf("workspace isolation failed: %#v, %v", otherWorkspaces, err)
	}
	unknown, err := database.ListWorkspaces(ctx, db, uuid.New())
	if err != nil || len(unknown) != 0 {
		t.Fatalf("unknown user can see workspaces: %#v, %v", unknown, err)
	}
	_, _, err = database.FindOrCreateUser(ctx, db, database.Identity{Provider: "github", Subject: "", DisplayName: "학생"})
	if err == nil {
		t.Fatal("empty subject accepted")
	}
}
