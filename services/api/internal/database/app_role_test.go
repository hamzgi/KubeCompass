package database_test

import (
	"context"
	"crypto/sha256"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

// Run only against an isolated disposable candidate database after migration
// and app-grants.sql. It writes real records and intentionally leaves them.
func TestRestrictedApplicationRole(t *testing.T) {
	dsn := os.Getenv("TEST_APP_DATABASE_URL")
	if dsn == "" || os.Getenv("TEST_APP_DATABASE_DISPOSABLE") != "1" {
		t.Skip("set TEST_APP_DATABASE_URL and TEST_APP_DATABASE_DISPOSABLE=1 for a disposable candidate database")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var superuser, canCreateSchemaObjects, canChangeMigrations bool
	if err := db.QueryRowContext(ctx, `SELECT r.rolsuper, has_schema_privilege(current_user, 'public', 'CREATE'), has_table_privilege(current_user, 'public.kubecompass_schema_migrations', 'INSERT') FROM pg_roles r WHERE r.rolname = current_user`).Scan(&superuser, &canCreateSchemaObjects, &canChangeMigrations); err != nil {
		t.Fatal(err)
	}
	if superuser || canCreateSchemaObjects || canChangeMigrations {
		t.Fatal("application role has schema or migration privileges")
	}

	subject := uuid.NewString()
	user, _, err := database.FindOrCreateUser(ctx, db, database.Identity{Provider: "github", Subject: subject, DisplayName: "test-user"})
	if err != nil {
		t.Fatalf("create identity: %v", err)
	}
	workspaces, err := database.ListWorkspaces(ctx, db, user.ID)
	if err != nil || len(workspaces) != 1 {
		t.Fatalf("list workspace: %v, count=%d", err, len(workspaces))
	}
	wid := workspaces[0].ID
	c, err := database.CreateCluster(ctx, db, user.ID, wid, "role-test")
	if err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	token, credential := sha256.Sum256([]byte("token-"+subject)), sha256.Sum256([]byte("credential-"+subject))
	if _, err := database.IssueAgentToken(ctx, db, user.ID, wid, c.ID, token[:]); err != nil {
		t.Fatalf("issue token: %v", err)
	}
	if _, err := database.EnrollAgent(ctx, db, token[:], credential[:]); err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if _, err := database.AgentHeartbeat(ctx, db, credential[:]); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if _, err := database.StoreAgentSummary(ctx, db, credential[:], cluster.Summary{Namespaces: 1, Pods: 2, Services: 1, ObservedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("store summary: %v", err)
	}
	if _, _, summary, err := database.ReadAgentSummary(ctx, db, user.ID, wid, c.ID); err != nil || summary == nil || summary.Pods != 2 {
		t.Fatalf("read summary: %v, %#v", err, summary)
	}
	if _, err := database.StoreAgentDocument(ctx, db, credential[:], "topology", []byte(`{"nodes":[],"edges":[]}`)); err != nil {
		t.Fatalf("store document: %v", err)
	}
	if _, _, payload, _, err := database.ReadAgentDocument(ctx, db, user.ID, wid, c.ID, "topology"); err != nil || len(payload) == 0 {
		t.Fatalf("read document: %v", err)
	}
	if err := database.RevokeAgent(ctx, db, user.ID, wid, c.ID); err != nil {
		t.Fatalf("revoke agent: %v", err)
	}
}
