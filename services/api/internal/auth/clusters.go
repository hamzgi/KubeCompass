package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

// Clusters uses only the session identity; a client cannot supply a user ID.
func (s *Server) Clusters(w http.ResponseWriter, r *http.Request, workspaceID string) {
	noCache(w)
	u, err := s.user(r)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "login required", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "session unavailable", http.StatusServiceUnavailable)
		return
	}
	wid, err := uuid.Parse(workspaceID)
	if err != nil {
		http.Error(w, "workspace not found", http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	switch r.Method {
	case http.MethodGet:
		items, err := database.ListClusters(ctx, s.db, u.ID, wid)
		if errors.Is(err, database.ErrNotFound) {
			http.Error(w, "workspace not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "clusters unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"clusters": items})
	case http.MethodPost:
		if r.Header.Get("Origin") != s.baseURL {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "application/json required", http.StatusUnsupportedMediaType)
			return
		}
		var payload struct {
			Name string `json:"name"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&payload); err != nil {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if err := dec.Decode(&struct{}{}); err != io.EOF {
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		cluster, err := database.CreateCluster(ctx, s.db, u.ID, wid, payload.Name)
		switch {
		case errors.Is(err, database.ErrNotFound):
			http.Error(w, "workspace not found", http.StatusNotFound)
		case errors.Is(err, database.ErrConflict):
			http.Error(w, "cluster name already exists", http.StatusConflict)
		case errors.Is(err, database.ErrInvalid):
			http.Error(w, "invalid cluster name", http.StatusBadRequest)
		case err != nil:
			http.Error(w, "cluster registration unavailable", http.StatusServiceUnavailable)
		default:
			writeJSON(w, http.StatusCreated, map[string]any{"cluster": cluster})
		}
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
