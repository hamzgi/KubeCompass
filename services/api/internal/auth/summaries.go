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
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

// ReceiveSummary authenticates the sending agent and derives its cluster on the server.
func (s *Server) ReceiveSummary(w http.ResponseWriter, r *http.Request) {
	noCache(w)
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer kc_agent_") || len(value) != len("Bearer kc_agent_")+43 {
		http.Error(w, "agent authentication required", http.StatusUnauthorized)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "application/json required", http.StatusUnsupportedMediaType)
		return
	}
	var body struct {
		SchemaVersion *int       `json:"schemaVersion"`
		Namespaces    *int       `json:"namespaces"`
		Pods          *int       `json:"pods"`
		Services      *int       `json:"services"`
		ObservedAt    *time.Time `json:"observedAt"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(&struct{}{}) != io.EOF || body.SchemaVersion == nil || *body.SchemaVersion != 1 || body.Namespaces == nil || body.Pods == nil || body.Services == nil || body.ObservedAt == nil || body.ObservedAt.IsZero() {
		http.Error(w, "invalid summary", 400)
		return
	}
	for _, n := range []int{*body.Namespaces, *body.Pods, *body.Services} {
		if n < 0 || n > 10000000 {
			http.Error(w, "invalid summary", 400)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	summary := cluster.Summary{Namespaces: *body.Namespaces, Pods: *body.Pods, Services: *body.Services, ObservedAt: body.ObservedAt.UTC()}
	id, err := database.StoreAgentSummary(ctx, s.db, digest(strings.TrimPrefix(value, "Bearer ")), summary)
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "agent authentication required", 401)
		return
	}
	if err != nil {
		http.Error(w, "summary unavailable", 503)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"clusterId": id.String()})
}

func (s *Server) ClusterSummary(w http.ResponseWriter, r *http.Request, workspaceID, clusterID string) {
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
	wid, e1 := uuid.Parse(workspaceID)
	cid, e2 := uuid.Parse(clusterID)
	if e1 != nil || e2 != nil {
		http.Error(w, "cluster not found", 404)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	name, registered, summary, err := database.ReadAgentSummary(ctx, s.db, u.ID, wid, cid)
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "cluster not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "summary unavailable", 503)
		return
	}
	stale := summary != nil && time.Since(summary.ReceivedAt) > 2*time.Minute
	writeJSON(w, http.StatusOK, map[string]any{"clusterName": name, "agentRegistered": registered, "summary": summary, "stale": stale})
}
