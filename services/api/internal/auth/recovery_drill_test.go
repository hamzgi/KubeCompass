package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

// This drill uses only synthetic data and two uniquely named disposable Docker
// containers. It never accepts a production database or external credentials.
func TestRecoveryDrill(t *testing.T) {
	if os.Getenv("KUBECOMPASS_RECOVERY_DRILL") != "1" {
		t.Skip("set KUBECOMPASS_RECOVERY_DRILL=1 to run the disposable Docker recovery drill")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	startDB := func() (string, *sql.DB, string) {
		t.Helper()
		name := "kc-recovery-" + strings.ReplaceAll(uuid.NewString(), "-", "")
		cmd := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--name", name,
			"-p", "127.0.0.1::5432", "-e", "POSTGRES_PASSWORD=drill-only-password",
			"-e", "POSTGRES_DB=kubecompass", "postgres:17.6")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("start disposable DB: %v: %s", err, output)
		}
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
		port, err := exec.CommandContext(ctx, "docker", "port", name, "5432/tcp").Output()
		if err != nil {
			t.Fatalf("get disposable DB port: %v", err)
		}
		dsn := fmt.Sprintf("postgres://postgres:drill-only-password@%s/kubecompass?sslmode=disable", strings.TrimSpace(string(port)))
		db, err := database.Open(dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		deadline := time.Now().Add(45 * time.Second)
		for db.PingContext(ctx) != nil {
			if time.Now().After(deadline) {
				t.Fatal("disposable DB did not become ready")
			}
			time.Sleep(500 * time.Millisecond)
		}
		return name, db, strings.TrimSpace(string(port))
	}
	sourceName, source, _ := startDB()
	if err := database.Migrate(ctx, source, migrations.Files); err != nil {
		t.Fatal(err)
	}
	// The provider is a local fake: no real GitHub credentials or network are used.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"drill-token","token_type":"bearer"}`))
		case "/user":
			_, _ = w.Write([]byte(`{"id":123456789,"login":"recovery-student"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	server := func(db *sql.DB) *Server {
		t.Helper()
		s, err := New(db, "drill-client", "drill-secret", "http://localhost:3000")
		if err != nil {
			t.Fatal(err)
		}
		s.config.Endpoint.AuthURL = provider.URL + "/authorize"
		s.config.Endpoint.TokenURL = provider.URL + "/token"
		s.userURL = provider.URL + "/user"
		return s
	}
	login := func(s *Server) *http.Cookie {
		t.Helper()
		start := httptest.NewRecorder()
		s.Login(start, httptest.NewRequest("GET", "/api/auth/github", nil))
		if start.Code != http.StatusFound {
			t.Fatalf("start login: %d", start.Code)
		}
		location, err := url.Parse(start.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		var stateCookieValue *http.Cookie
		for _, c := range start.Result().Cookies() {
			if c.Name == stateCookie {
				stateCookieValue = c
			}
		}
		if stateCookieValue == nil {
			t.Fatal("missing OAuth state cookie")
		}
		callback := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/auth/github/callback?code=drill&state="+url.QueryEscape(location.Query().Get("state")), nil)
		req.AddCookie(stateCookieValue)
		s.Callback(callback, req)
		if callback.Code != http.StatusSeeOther {
			t.Fatalf("OAuth callback: %d", callback.Code)
		}
		for _, c := range callback.Result().Cookies() {
			if c.Name == sessionCookie && c.Value != "" {
				return c
			}
		}
		t.Fatal("missing session cookie")
		return nil
	}
	before := server(source)
	oldSession := login(before)
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(oldSession)
	owner, err := before.user(req)
	if err != nil {
		t.Fatal(err)
	}
	workspaces, err := database.ListWorkspaces(ctx, source, owner.ID)
	if err != nil || len(workspaces) != 1 {
		t.Fatalf("source workspace: %v", err)
	}
	workspace := workspaces[0].ID.String()
	c, err := database.CreateCluster(ctx, source, owner.ID, workspaces[0].ID, "recovery-drill")
	if err != nil {
		t.Fatal(err)
	}
	cluster := c.ID.String()
	enroll := func(s *Server, cookie *http.Cookie) string {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Origin", "http://localhost:3000")
		r.AddCookie(cookie)
		s.IssueAgentToken(w, r, workspace, cluster)
		if w.Code != http.StatusCreated {
			t.Fatalf("issue registration token: %d", w.Code)
		}
		var issued struct {
			RegistrationToken string `json:"registrationToken"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil {
			t.Fatal(err)
		}
		payload, _ := json.Marshal(map[string]string{"registrationToken": issued.RegistrationToken})
		w = httptest.NewRecorder()
		r = httptest.NewRequest("POST", "/", bytes.NewReader(payload))
		r.Header.Set("Content-Type", "application/json")
		s.EnrollAgent(w, r)
		if w.Code != http.StatusCreated {
			t.Fatalf("enroll agent: %d", w.Code)
		}
		var response struct {
			Credential string `json:"agentCredential"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Credential == "" {
			t.Fatal("missing agent credential")
		}
		return response.Credential
	}
	heartbeat := func(s *Server, credential string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set("Authorization", "Bearer "+credential)
		s.AgentHeartbeat(w, r)
		return w.Code
	}
	sendSummary := func(s *Server, credential string, pods int) {
		t.Helper()
		body := fmt.Sprintf(`{"schemaVersion":1,"namespaces":1,"pods":%d,"services":1,"observedAt":%q}`, pods, time.Now().UTC().Format(time.RFC3339))
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+credential)
		r.Header.Set("Content-Type", "application/json")
		s.ReceiveSummary(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("agent summary: %d", w.Code)
		}
	}
	readSummary := func(s *Server, cookie *http.Cookie, expectedPods int) {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/", nil)
		r.AddCookie(cookie)
		s.ClusterSummary(w, r, workspace, cluster)
		var data struct {
			Summary *struct {
				Pods int `json:"pods"`
			} `json:"summary"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &data) != nil || data.Summary == nil || data.Summary.Pods != expectedPods {
			t.Fatalf("restored summary mismatch: status %d", w.Code)
		}
	}
	oldAgent := enroll(before, oldSession)
	if heartbeat(before, oldAgent) != http.StatusOK {
		t.Fatal("source agent heartbeat failed")
	}
	sendSummary(before, oldAgent, 2)
	archive, err := exec.CommandContext(ctx, "docker", "exec", sourceName, "pg_dump", "-U", "postgres", "-d", "kubecompass", "--format=custom", "--no-owner", "--no-privileges").Output()
	if err != nil || len(archive) == 0 {
		t.Fatalf("dump test database: %v", err)
	}
	targetName, target, address := startDB()
	restore := exec.CommandContext(ctx, "docker", "exec", "-i", targetName, "pg_restore", "--exit-on-error", "--single-transaction", "--no-owner", "--no-privileges", "-U", "postgres", "-d", "kubecompass")
	restore.Stdin = bytes.NewReader(archive)
	if output, err := restore.CombinedOutput(); err != nil {
		t.Fatalf("restore test database: %v: %s", err, output)
	}
	if err := database.Migrate(ctx, target, migrations.Files); err != nil {
		t.Fatalf("migrate restored database: %v", err)
	}
	// A logical dump does not restore roles, grants, or separate secret files.
	if _, err := target.ExecContext(ctx, `CREATE ROLE kubecompass_app LOGIN PASSWORD 'drill-app-password' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT CONNECT ON DATABASE kubecompass TO kubecompass_app; GRANT USAGE ON SCHEMA public TO kubecompass_app`); err != nil {
		t.Fatal(err)
	}
	grants, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "deploy", "central", "app-grants.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.ExecContext(ctx, string(grants)); err != nil {
		t.Fatalf("apply app grants: %v", err)
	}
	// Restoring an older snapshot can resurrect credentials revoked since then.
	if _, err := target.ExecContext(ctx, `BEGIN; DELETE FROM oauth_login_attempts; DELETE FROM user_sessions; DELETE FROM agent_registration_tokens; DELETE FROM agents; COMMIT`); err != nil {
		t.Fatalf("invalidate restored credentials: %v", err)
	}
	app, err := database.Open(fmt.Sprintf("postgres://kubecompass_app:drill-app-password@%s/kubecompass?sslmode=disable", address))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	var superuser, canCreate bool
	if err := app.QueryRowContext(ctx, `SELECT r.rolsuper, has_schema_privilege(current_user, 'public', 'CREATE') FROM pg_roles r WHERE r.rolname = current_user`).Scan(&superuser, &canCreate); err != nil || superuser || canCreate {
		t.Fatalf("restored application role is not restricted: %v", err)
	}
	after := server(app)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(oldSession)
	after.Workspaces(w, r)
	if w.Code != http.StatusUnauthorized || heartbeat(after, oldAgent) != http.StatusUnauthorized {
		t.Fatal("old session or agent credential survived recovery invalidation")
	}
	newSession := login(after)
	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(newSession)
	after.Clusters(w, r, workspace)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "recovery-drill") {
		t.Fatalf("restored cluster unavailable: %d", w.Code)
	}
	readSummary(after, newSession, 2)
	newAgent := enroll(after, newSession)
	if heartbeat(after, newAgent) != http.StatusOK {
		t.Fatal("re-enrolled agent heartbeat failed")
	}
	sendSummary(after, newAgent, 3)
	readSummary(after, newSession, 3)
}
