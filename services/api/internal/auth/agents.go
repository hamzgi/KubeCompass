package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

// IssueAgentToken is available only to the workspace owner/admin using a session.
func (s *Server) IssueAgentToken(w http.ResponseWriter, r *http.Request, workspaceID, clusterID string) {
	noCache(w)
	if r.Header.Get("Origin") != s.baseURL {
		http.Error(w, "invalid origin", http.StatusForbidden)
		return
	}
	u, err := s.user(r)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "login required", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "session unavailable", 503)
		return
	}
	wid, e1 := uuid.Parse(workspaceID)
	cid, e2 := uuid.Parse(clusterID)
	if e1 != nil || e2 != nil {
		http.Error(w, "cluster not found", 404)
		return
	}
	raw, err := randomToken()
	if err != nil {
		http.Error(w, "token unavailable", 500)
		return
	}
	token := "kc_reg_" + raw
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	expires, err := database.IssueAgentToken(ctx, s.db, u.ID, wid, cid, digest(token))
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "cluster not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "token unavailable", 503)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"registrationToken": token, "expiresAt": expires})
}

func (s *Server) RevokeAgent(w http.ResponseWriter, r *http.Request, workspaceID, clusterID string) {
	noCache(w)
	if r.Header.Get("Origin") != s.baseURL {
		http.Error(w, "invalid origin", http.StatusForbidden)
		return
	}
	u, err := s.user(r)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "login required", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "session unavailable", 503)
		return
	}
	wid, e1 := uuid.Parse(workspaceID)
	cid, e2 := uuid.Parse(clusterID)
	if e1 != nil || e2 != nil {
		http.Error(w, "cluster not found", 404)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	err = database.RevokeAgent(ctx, s.db, u.ID, wid, cid)
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "cluster not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "revocation unavailable", 503)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// EnrollAgent exchanges a one-use registration token for an agent credential.
func (s *Server) EnrollAgent(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "application/json required", 415)
		return
	}
	var body struct {
		RegistrationToken string `json:"registrationToken"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(&struct{}{}) != io.EOF || len(body.RegistrationToken) != 50 || !strings.HasPrefix(body.RegistrationToken, "kc_reg_") {
		http.Error(w, "invalid enrollment", 400)
		return
	}
	raw, err := randomToken()
	if err != nil {
		http.Error(w, "enrollment unavailable", 500)
		return
	}
	credential := "kc_agent_" + raw
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	id, err := database.EnrollAgent(ctx, s.db, digest(body.RegistrationToken), digest(credential))
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "invalid or expired registration token", 401)
		return
	}
	if err != nil {
		http.Error(w, "enrollment unavailable", 503)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"clusterId": id.String(), "agentCredential": credential})
}

func (s *Server) AgentHeartbeat(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer kc_agent_") || len(value) != len("Bearer kc_agent_")+43 {
		http.Error(w, "agent authentication required", 401)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	id, err := database.AgentHeartbeat(ctx, s.db, digest(strings.TrimPrefix(value, "Bearer ")))
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "agent authentication required", 401)
		return
	}
	if err != nil {
		http.Error(w, "heartbeat unavailable", 503)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusterId": id.String()})
}
