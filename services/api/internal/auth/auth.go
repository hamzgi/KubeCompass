// Package auth implements an opt-in GitHub OAuth login for the local prototype.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
	"golang.org/x/oauth2"
)

const sessionCookie = "kubecompass_session"
const stateCookie = "kubecompass_oauth_state"

type Server struct {
	db      *sql.DB
	config  oauth2.Config
	baseURL string
	secure  bool
	userURL string
	client  *http.Client
}

// New requires an exact public browser origin; HTTP is limited to localhost.
func New(db *sql.DB, clientID, clientSecret, base string) (*Server, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))) {
		return nil, errors.New("PUBLIC_BASE_URL must be an HTTPS origin or a localhost HTTP origin")
	}
	if db == nil || clientID == "" || clientSecret == "" {
		return nil, errors.New("database and GitHub OAuth credentials are required")
	}
	base = strings.TrimSuffix(base, "/")
	return &Server{db: db, baseURL: base, secure: u.Scheme == "https", userURL: "https://api.github.com/user", client: &http.Client{Timeout: 10 * time.Second}, config: oauth2.Config{ClientID: clientID, ClientSecret: clientSecret, RedirectURL: base + "/api/auth/github/callback", Endpoint: oauth2.Endpoint{AuthURL: "https://github.com/login/oauth/authorize", TokenURL: "https://github.com/login/oauth/access_token", AuthStyle: oauth2.AuthStyleInParams}}}, nil
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func digest(value string) []byte { h := sha256.Sum256([]byte(value)); return h[:] }
func (s *Server) cookie(w http.ResponseWriter, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func noCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) Login(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	state, err := randomToken()
	if err != nil {
		http.Error(w, "login unavailable", 500)
		return
	}
	verifier := oauth2.GenerateVerifier()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	_, err = s.db.ExecContext(ctx, `INSERT INTO oauth_login_attempts(state_hash,code_verifier,expires_at) VALUES ($1,$2,now()+interval '10 minutes')`, digest(state), verifier)
	if err != nil {
		http.Error(w, "login unavailable", 503)
		return
	}
	s.cookie(w, stateCookie, state, 600)
	http.Redirect(w, r, s.config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

func (s *Server) Callback(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	state, code := r.URL.Query().Get("state"), r.URL.Query().Get("code")
	cookie, err := r.Cookie(stateCookie)
	s.cookie(w, stateCookie, "", -1)
	if err != nil || len(state) != 43 || len(cookie.Value) != 43 || subtle.ConstantTimeCompare([]byte(state), []byte(cookie.Value)) != 1 || code == "" || len(code) > 2048 {
		http.Error(w, "invalid login request", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var verifier string
	err = s.db.QueryRowContext(ctx, `DELETE FROM oauth_login_attempts WHERE state_hash=$1 AND expires_at > now() RETURNING code_verifier`, digest(state)).Scan(&verifier)
	if err != nil {
		http.Error(w, "login request expired or already used", http.StatusBadRequest)
		return
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, s.client)
	token, err := s.config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		http.Error(w, "GitHub login failed", http.StatusBadGateway)
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.userURL, nil)
	if err != nil {
		http.Error(w, "GitHub login failed", 500)
		return
	}
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "KubeCompass")
	resp, err := s.client.Do(req)
	if err != nil {
		http.Error(w, "GitHub login failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	var profile struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&profile) != nil || profile.ID <= 0 || profile.Login == "" {
		http.Error(w, "GitHub login failed", http.StatusBadGateway)
		return
	}
	user, _, err := database.FindOrCreateUser(ctx, s.db, database.Identity{Provider: "github", Subject: strconv.FormatInt(profile.ID, 10), DisplayName: profile.Login})
	if err != nil {
		http.Error(w, "login unavailable", 503)
		return
	}
	session, err := randomToken()
	if err != nil {
		http.Error(w, "login unavailable", 500)
		return
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO user_sessions(token_hash,user_id,expires_at) VALUES ($1,$2,now()+interval '12 hours')`, digest(session), user.ID)
	if err != nil {
		http.Error(w, "login unavailable", 503)
		return
	}
	s.cookie(w, sessionCookie, session, 12*60*60)
	http.Redirect(w, r, s.baseURL+"/", http.StatusSeeOther)
}

func (s *Server) user(r *http.Request) (database.User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || len(c.Value) != 43 {
		return database.User{}, sql.ErrNoRows
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var u database.User
	err = s.db.QueryRowContext(ctx, `SELECT u.id,u.display_name FROM user_sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.expires_at>now()`, digest(c.Value)).Scan(&u.ID, &u.DisplayName)
	return u, err
}

func (s *Server) Session(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	u, err := s.user(r)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "authenticated": false})
		return
	}
	if err != nil {
		http.Error(w, "session unavailable", 503)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "authenticated": true, "user": map[string]string{"id": u.ID.String(), "displayName": u.DisplayName}})
}

func (s *Server) Workspaces(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	u, err := s.user(r)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "login required", 401)
		return
	}
	if err != nil {
		http.Error(w, "session unavailable", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	items, err := database.ListWorkspaces(ctx, s.db, u.ID)
	if err != nil {
		http.Error(w, "workspaces unavailable", 503)
		return
	}
	type item struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
		Role string    `json:"role"`
	}
	out := make([]item, 0, len(items))
	for _, v := range items {
		out = append(out, item{v.ID, v.Name, v.Role})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": out})
}

func (s *Server) Logout(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	if r.Header.Get("Origin") != s.baseURL {
		http.Error(w, "invalid origin", http.StatusForbidden)
		return
	}
	c, err := r.Cookie(sessionCookie)
	if err == nil && len(c.Value) == 43 {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		if _, err := s.db.ExecContext(ctx, `DELETE FROM user_sessions WHERE token_hash=$1`, digest(c.Value)); err != nil {
			http.Error(w, "logout unavailable", 503)
			return
		}
	}
	s.cookie(w, sessionCookie, "", -1)
	w.WriteHeader(http.StatusNoContent)
}
func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

// Disabled reports that OAuth has not been configured in local development.
func Disabled(w http.ResponseWriter, _ *http.Request) {
	noCache(w)
	writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "authenticated": false})
}
