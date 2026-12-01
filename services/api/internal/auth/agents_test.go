package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/agent"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

func TestAgentEnrollmentIntegration(t *testing.T) {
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
	owner, _, err := database.FindOrCreateUser(ctx, db, database.Identity{Provider: "github", Subject: uuid.NewString(), DisplayName: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := database.FindOrCreateUser(ctx, db, database.Identity{Provider: "github", Subject: uuid.NewString(), DisplayName: "other"})
	if err != nil {
		t.Fatal(err)
	}
	workspaces, err := database.ListWorkspaces(ctx, db, owner.ID)
	if err != nil || len(workspaces) != 1 {
		t.Fatal("owner workspace missing", err)
	}
	wid := workspaces[0].ID
	cluster, err := database.CreateCluster(ctx, db, owner.ID, wid, "agent-test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(db, "id", "secret", "http://localhost:3000")
	if err != nil {
		t.Fatal(err)
	}
	session := func(userID uuid.UUID) *http.Cookie {
		raw, err := randomToken()
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.ExecContext(ctx, `INSERT INTO user_sessions(token_hash,user_id,expires_at) VALUES ($1,$2,now()+interval '1 hour')`, digest(raw), userID)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: sessionCookie, Value: raw}
	}
	a, b := session(owner.ID), session(other.ID)
	issue := func(cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Origin", origin)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		s.IssueAgentToken(w, r, wid.String(), cluster.ID.String())
		return w
	}
	if got := issue(b, "http://localhost:3000").Code; got != 404 {
		t.Fatalf("foreign token issue: %d", got)
	}
	if got := issue(a, "https://attacker.invalid").Code; got != 403 {
		t.Fatalf("cross-origin issue: %d", got)
	}
	tokenFrom := func(w *httptest.ResponseRecorder) string {
		if w.Code != 201 {
			t.Fatalf("token issue %d: %s", w.Code, w.Body.String())
		}
		var data struct {
			Token string `json:"registrationToken"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || data.Token == "" {
			t.Fatal("token missing")
		}
		return data.Token
	}
	enroll := func(token string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		body, _ := json.Marshal(map[string]string{"registrationToken": token})
		r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		s.EnrollAgent(w, r)
		return w
	}
	heartbeat := func(credential string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Authorization", "Bearer "+credential)
		s.AgentHeartbeat(w, r)
		return w.Code
	}
	first := tokenFrom(issue(a, "http://localhost:3000"))
	second := tokenFrom(issue(a, "http://localhost:3000"))
	if got := enroll(first).Code; got != 401 {
		t.Fatalf("reissued old token accepted: %d", got)
	}
	var wg sync.WaitGroup
	responses := make(chan *httptest.ResponseRecorder, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); responses <- enroll(second) }()
	}
	wg.Wait()
	close(responses)
	var credential string
	created, rejected := 0, 0
	for result := range responses {
		switch result.Code {
		case 201:
			created++
			var data struct {
				Credential string `json:"agentCredential"`
				ClusterID  string `json:"clusterId"`
			}
			if err := json.Unmarshal(result.Body.Bytes(), &data); err != nil || data.ClusterID != cluster.ID.String() {
				t.Fatal("wrong cluster")
			}
			credential = data.Credential
		case 401:
			rejected++
		default:
			t.Fatalf("enroll returned %d", result.Code)
		}
	}
	if created != 1 || rejected != 1 || credential == "" {
		t.Fatalf("concurrent redemption created=%d rejected=%d", created, rejected)
	}
	if heartbeat(credential) != 200 || heartbeat("kc_agent_invalid") != 401 {
		t.Fatal("heartbeat authentication failed")
	}
	list, err := database.ListClusters(ctx, db, owner.ID, wid)
	if err != nil || len(list) != 1 || !list[0].AgentRegistered || list[0].LastSeenAt == nil {
		t.Fatal("heartbeat not reflected in list", err)
	}
	third := tokenFrom(issue(a, "http://localhost:3000"))
	if heartbeat(credential) != 200 {
		t.Fatal("issue revoked active agent prematurely")
	}
	rotated := enroll(third)
	if rotated.Code != 201 {
		t.Fatalf("rotation failed: %d", rotated.Code)
	}
	var data struct {
		Credential string `json:"agentCredential"`
	}
	if err := json.Unmarshal(rotated.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if heartbeat(credential) != 401 || heartbeat(data.Credential) != 200 {
		t.Fatal("credential rotation failed")
	}
	expiring := tokenFrom(issue(a, "http://localhost:3000"))
	if _, err := db.ExecContext(ctx, `UPDATE agent_registration_tokens SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, digest(expiring)); err != nil {
		t.Fatal(err)
	}
	if enroll(expiring).Code != 401 {
		t.Fatal("expired token accepted")
	}
	// A token must also expire while redemption waits for a cluster row lock.
	waiting := tokenFrom(issue(a, "http://localhost:3000"))
	if _, err := db.ExecContext(ctx, `UPDATE agent_registration_tokens SET expires_at=clock_timestamp()+interval '1 second' WHERE token_hash=$1`, digest(waiting)); err != nil {
		t.Fatal(err)
	}
	lock, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.ExecContext(ctx, `SELECT id FROM clusters WHERE id=$1 FOR UPDATE`, cluster.ID); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan int, 1)
	go func() { blocked <- enroll(waiting).Code }()
	time.Sleep(1500 * time.Millisecond)
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := <-blocked; got != 401 {
		t.Fatalf("token accepted after expiring while blocked: %d", got)
	}
	pending := tokenFrom(issue(a, "http://localhost:3000"))
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Origin", "http://localhost:3000")
	r.AddCookie(a)
	s.RevokeAgent(w, r, wid.String(), cluster.ID.String())
	if w.Code != 204 || heartbeat(data.Credential) != 401 || enroll(pending).Code != 401 {
		t.Fatal("revocation failed")
	}
	// Exercise the real agent client against the real enrollment handlers and DB.
	registration := tokenFrom(issue(a, "http://localhost:3000"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/agent/enroll", s.EnrollAgent)
	mux.HandleFunc("POST /api/v1/agent/heartbeat", s.AgentHeartbeat)
	server := httptest.NewServer(mux)
	defer server.Close()
	client, err := agent.New(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "agent-credential.json")
	creds, err := client.LoadOrEnroll(ctx, path, registration)
	if err != nil || creds.ClusterID != cluster.ID.String() {
		t.Fatalf("agent enrollment: %v", err)
	}
	if err := client.Heartbeat(ctx, creds); err != nil {
		t.Fatal(err)
	}
	restarted, err := client.LoadOrEnroll(ctx, path, "")
	if err != nil || restarted != creds {
		t.Fatal("agent restart lost credentials", err)
	}
}
