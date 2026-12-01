package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"github.com/hamzgi/KubeCompass/services/api/migrations"
)

func TestOAuthSessionIntegration(t *testing.T) {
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
	var challenge string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil {
				t.Error(err)
			}
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
				t.Error("invalid PKCE verifier")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"` + r.Form.Get("code") + `","token_type":"bearer"}`))
		case "/user":
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("Authorization") == "Bearer code-a" {
				_, _ = w.Write([]byte(`{"id":123456,"login":"alice"}`))
			} else {
				_, _ = w.Write([]byte(`{"id":123457,"login":"bob"}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	s, err := New(db, "client", "secret", "http://localhost:3000")
	if err != nil {
		t.Fatal(err)
	}
	s.config.Endpoint.AuthURL = provider.URL + "/authorize"
	s.config.Endpoint.TokenURL = provider.URL + "/token"
	s.userURL = provider.URL + "/user"
	login := func(code string) *http.Cookie {
		start := httptest.NewRecorder()
		s.Login(start, httptest.NewRequest("GET", "/api/auth/github", nil))
		if start.Code != 302 {
			t.Fatalf("login %d", start.Code)
		}
		location, err := url.Parse(start.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		challenge = location.Query().Get("code_challenge")
		if challenge == "" || location.Query().Get("code_challenge_method") != "S256" {
			t.Fatal("PKCE missing")
		}
		state := location.Query().Get("state")
		var stateC *http.Cookie
		for _, c := range start.Result().Cookies() {
			if c.Name == stateCookie {
				stateC = c
			}
		}
		if stateC == nil || !stateC.HttpOnly {
			t.Fatal("state cookie missing")
		}
		bad := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/auth/github/callback?code="+code+"&state=wrong", nil)
		req.AddCookie(stateC)
		s.Callback(bad, req)
		if bad.Code != 400 {
			t.Fatalf("invalid state accepted: %d", bad.Code)
		}
		callback := httptest.NewRecorder()
		req = httptest.NewRequest("GET", "/api/auth/github/callback?code="+code+"&state="+state, nil)
		req.AddCookie(stateC)
		s.Callback(callback, req)
		if callback.Code != 303 {
			t.Fatalf("callback %d: %s", callback.Code, callback.Body.String())
		}
		replay := httptest.NewRecorder()
		s.Callback(replay, req)
		if replay.Code != 400 {
			t.Fatalf("replay accepted: %d", replay.Code)
		}
		for _, c := range callback.Result().Cookies() {
			if c.Name == sessionCookie && c.Value != "" {
				if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
					t.Fatal("insecure cookie")
				}
				return c
			}
		}
		t.Fatal("session cookie missing")
		return nil
	}
	a, b := login("code-a"), login("code-b")
	getWorkspaces := func(c *http.Cookie) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/v1/workspaces", nil)
		r.AddCookie(c)
		s.Workspaces(w, r)
		if w.Code != 200 {
			t.Fatalf("workspace %d", w.Code)
		}
		var data struct {
			Workspaces []struct {
				ID string `json:"id"`
			} `json:"workspaces"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || len(data.Workspaces) != 1 {
			t.Fatalf("workspace response %s", w.Body.String())
		}
		return data.Workspaces[0].ID
	}
	workspaceA, workspaceB := getWorkspaces(a), getWorkspaces(b)
	if workspaceA == workspaceB {
		t.Fatal("workspace isolation failed")
	}
	clusterRequest := func(cookie *http.Cookie, workspace, method, origin, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/v1/workspaces/"+workspace+"/clusters", strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if method == "POST" {
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
		}
		s.Clusters(w, r, workspace)
		return w
	}
	if got := clusterRequest(nil, workspaceA, "GET", "", "").Code; got != 401 {
		t.Fatalf("anonymous list: %d", got)
	}
	if got := clusterRequest(b, workspaceA, "GET", "", "").Code; got != 404 {
		t.Fatalf("foreign list: %d", got)
	}
	if got := clusterRequest(b, workspaceA, "POST", "http://localhost:3000", `{"name":"foreign"}`).Code; got != 404 {
		t.Fatalf("foreign create: %d", got)
	}
	if got := clusterRequest(a, workspaceA, "POST", "https://other.invalid", `{"name":"demo"}`).Code; got != 403 {
		t.Fatalf("cross-origin create: %d", got)
	}
	if got := clusterRequest(a, workspaceA, "POST", "http://localhost:3000", `{"name":"demo","userId":"attacker"}`).Code; got != 400 {
		t.Fatalf("forged user accepted: %d", got)
	}
	if got := clusterRequest(a, workspaceA, "POST", "http://localhost:3000", `{"name":"demo"}`).Code; got != 201 {
		t.Fatalf("create: %d", got)
	}
	if got := clusterRequest(a, workspaceA, "POST", "http://localhost:3000", `{"name":"demo"}`).Code; got != 409 {
		t.Fatalf("duplicate: %d", got)
	}
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- clusterRequest(a, workspaceA, "POST", "http://localhost:3000", `{"name":"concurrent"}`).Code
		}()
	}
	wg.Wait()
	close(statuses)
	created, conflict := 0, 0
	for status := range statuses {
		if status == 201 {
			created++
		}
		if status == 409 {
			conflict++
		}
	}
	if created != 1 || conflict != 1 {
		t.Fatalf("concurrent duplicate: created=%d conflict=%d", created, conflict)
	}
	if got := clusterRequest(a, workspaceA, "GET", "", ""); got.Code != 200 || !strings.Contains(got.Body.String(), `"name":"demo"`) {
		t.Fatalf("owner list: %d %s", got.Code, got.Body.String())
	}
	if got := clusterRequest(b, workspaceB, "GET", "", ""); got.Code != 200 || strings.Contains(got.Body.String(), `demo`) {
		t.Fatalf("other list: %d %s", got.Code, got.Body.String())
	}
	userB, err := s.user(func() *http.Request { r := httptest.NewRequest("GET", "/", nil); r.AddCookie(b); return r }())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO memberships(workspace_id,user_id,role) VALUES ($1,$2,'viewer')`, workspaceA, userB.ID); err != nil {
		t.Fatal(err)
	}
	if got := clusterRequest(b, workspaceA, "GET", "", "").Code; got != 200 {
		t.Fatalf("viewer list: %d", got)
	}
	if got := clusterRequest(b, workspaceA, "POST", "http://localhost:3000", `{"name":"viewer"}`).Code; got != 404 {
		t.Fatalf("viewer create: %d", got)
	}
	unauth := httptest.NewRecorder()
	s.Workspaces(unauth, httptest.NewRequest("GET", "/api/v1/workspaces", nil))
	if unauth.Code != 401 {
		t.Fatal("anonymous workspace access")
	}
	logout := func(origin string) int {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/auth/logout", nil)
		r.Header.Set("Origin", origin)
		r.AddCookie(a)
		s.Logout(w, r)
		return w.Code
	}
	if logout("https://attacker.invalid") != 403 {
		t.Fatal("cross-origin logout accepted")
	}
	if logout("http://localhost:3000") != 204 {
		t.Fatal("logout failed")
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/auth/session", nil)
	r.AddCookie(a)
	s.Session(w, r)
	if !strings.Contains(w.Body.String(), `"authenticated":false`) {
		t.Fatalf("revoked session accepted: %s", w.Body.String())
	}
	if _, err := db.ExecContext(ctx, `UPDATE user_sessions SET expires_at=now()-interval '1 second' WHERE token_hash=$1`, digest(b.Value)); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/api/v1/workspaces", nil)
	r.AddCookie(b)
	s.Workspaces(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("expired session accepted")
	}
}

func TestRejectUnsafePublicOrigin(t *testing.T) {
	for _, raw := range []string{"http://example.com", "https://example.com/path", "https://user@example.com", "https://example.com?x=1"} {
		if _, err := New(&sql.DB{}, "id", "secret", raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if _, err := New(&sql.DB{}, "id", "secret", "http://localhost:3000"); err != nil {
		t.Fatal(err)
	}
}
