package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/hamzgi/KubeCompass/services/api/internal/cluster"
)

type AgentSummary struct {
	cluster.Summary
	ReceivedAt time.Time `json:"receivedAt"`
}

// StoreAgentSummary locks the credential row so revocation and uploads serialize.
// The client never supplies a cluster ID.
func StoreAgentSummary(ctx context.Context, db *sql.DB, hash []byte, summary cluster.Summary) (uuid.UUID, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, fmt.Errorf("begin summary: %w", err)
	}
	defer tx.Rollback()
	var id uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT cluster_id FROM agents WHERE credential_hash=$1`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("authenticate agent: %w", err)
	}
	var locked uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT id FROM clusters WHERE id=$1 FOR UPDATE`, id).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("lock cluster: %w", err)
	}
	err = tx.QueryRowContext(ctx, `SELECT cluster_id FROM agents WHERE cluster_id=$1 AND credential_hash=$2 FOR UPDATE`, id, hash).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("authenticate agent: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agent_cluster_summaries(cluster_id,namespaces,pods,services,observed_at,received_at) VALUES($1,$2,$3,$4,$5,clock_timestamp()) ON CONFLICT(cluster_id) DO UPDATE SET namespaces=EXCLUDED.namespaces,pods=EXCLUDED.pods,services=EXCLUDED.services,observed_at=EXCLUDED.observed_at,received_at=EXCLUDED.received_at`, id, summary.Namespaces, summary.Pods, summary.Services, summary.ObservedAt)
	if err != nil {
		return uuid.Nil, fmt.Errorf("save summary: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return uuid.Nil, fmt.Errorf("commit summary: %w", err)
	}
	return id, nil
}

// ReadAgentSummary returns nil when the authorized cluster has no snapshot.
func ReadAgentSummary(ctx context.Context, db *sql.DB, userID, workspaceID, clusterID uuid.UUID) (string, bool, *AgentSummary, error) {
	var ns, pods, services sql.NullInt64
	var observed, received sql.NullTime
	var name string
	var registered bool
	err := db.QueryRowContext(ctx, `SELECT c.name,(a.cluster_id IS NOT NULL),s.namespaces,s.pods,s.services,s.observed_at,s.received_at FROM clusters c JOIN memberships m ON m.workspace_id=c.workspace_id LEFT JOIN agents a ON a.cluster_id=c.id LEFT JOIN agent_cluster_summaries s ON s.cluster_id=c.id WHERE c.id=$1 AND c.workspace_id=$2 AND m.user_id=$3`, clusterID, workspaceID, userID).Scan(&name, &registered, &ns, &pods, &services, &observed, &received)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil, ErrNotFound
	}
	if err != nil {
		return "", false, nil, fmt.Errorf("read summary: %w", err)
	}
	if !received.Valid {
		return name, registered, nil, nil
	}
	return name, registered, &AgentSummary{Summary: cluster.Summary{Namespaces: int(ns.Int64), Pods: int(pods.Int64), Services: int(services.Int64), ObservedAt: observed.Time}, ReceivedAt: received.Time}, nil
}
