package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
	"github.com/hamzgi/KubeCompass/services/api/internal/database"
)

func (s *Server) ReceiveDocument(w http.ResponseWriter, r *http.Request, kind string) {
	noCache(w)
	value := r.Header.Get("Authorization")
	if !strings.HasPrefix(value, "Bearer kc_agent_") || len(value) != len("Bearer kc_agent_")+43 {
		http.Error(w, "agent authentication required", 401)
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		http.Error(w, "application/json required", 415)
		return
	}
	var body struct {
		SchemaVersion *int            `json:"schemaVersion"`
		Document      json.RawMessage `json:"document"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(&struct{}{}) != io.EOF || body.SchemaVersion == nil || *body.SchemaVersion != 1 || len(body.Document) == 0 {
		http.Error(w, "invalid document", 400)
		return
	}
	var canonical []byte
	switch kind {
	case "topology":
		var v cluster.Topology
		d := json.NewDecoder(bytes.NewReader(body.Document))
		d.DisallowUnknownFields()
		if d.Decode(&v) != nil || d.Decode(&struct{}{}) != io.EOF || v.ObservedAt.IsZero() || v.Nodes == nil || v.Edges == nil || len(v.Nodes) > 20000 || len(v.Edges) > 50000 {
			http.Error(w, "invalid topology", 400)
			return
		}
		for _, node := range v.Nodes {
			if node.Kind != "Namespace" && node.Kind != "Pod" && node.Kind != "Service" && node.Kind != "ServiceAccount" {
				http.Error(w, "invalid topology", 400)
				return
			}
		}
		canonical, err = json.Marshal(v)
	case "security":
		var v cluster.SecurityReport
		d := json.NewDecoder(bytes.NewReader(body.Document))
		d.DisallowUnknownFields()
		if d.Decode(&v) != nil || d.Decode(&struct{}{}) != io.EOF || v.ObservedAt.IsZero() || v.Issues == nil || len(v.Issues) > 20000 {
			http.Error(w, "invalid security report", 400)
			return
		}
		// Never allow a compromised Agent to inject arbitrary clickable URLs.
		for i := range v.Issues {
			if v.Issues[i].Severity != "critical" && v.Issues[i].Severity != "high" && v.Issues[i].Severity != "medium" && v.Issues[i].Severity != "low" {
				http.Error(w, "invalid security report", 400)
				return
			}
			refs := make([]cluster.SecurityReference, 0, len(v.Issues[i].References))
			for _, ref := range v.Issues[i].References {
				u, e := url.Parse(ref.URL)
				if e == nil && u.Scheme == "https" && u.User == nil && (u.Hostname() == "kubernetes.io" || u.Hostname() == "docs.aws.amazon.com" || u.Hostname() == "www.cisecurity.org" || u.Hostname() == "cisecurity.org") {
					refs = append(refs, ref)
				}
			}
			v.Issues[i].References = refs
		}
		canonical, err = json.Marshal(v)
	default:
		http.Error(w, "invalid document", 400)
		return
	}
	if err != nil {
		http.Error(w, "invalid document", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	id, err := database.StoreAgentDocument(ctx, s.db, digest(strings.TrimPrefix(value, "Bearer ")), kind, canonical)
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "agent authentication required", 401)
		return
	}
	if err != nil {
		http.Error(w, "document unavailable", 503)
		return
	}
	writeJSON(w, 200, map[string]any{"clusterId": id.String()})
}

func (s *Server) ClusterDocument(w http.ResponseWriter, r *http.Request, workspaceID, clusterID, kind string) {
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
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	name, registered, payload, received, err := database.ReadAgentDocument(ctx, s.db, u.ID, wid, cid, kind)
	if errors.Is(err, database.ErrNotFound) {
		http.Error(w, "cluster not found", 404)
		return
	}
	if err != nil {
		http.Error(w, "document unavailable", 503)
		return
	}
	stale := received != nil && time.Since(*received) > 2*time.Minute
	writeJSON(w, 200, map[string]any{"clusterName": name, "agentRegistered": registered, "document": payload, "receivedAt": received, "stale": stale})
}
