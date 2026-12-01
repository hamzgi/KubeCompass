package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// IssueAgentToken replaces only the pending registration token. Existing agents
// remain valid until a new agent successfully enrolls.
func IssueAgentToken(ctx context.Context, db *sql.DB, userID, workspaceID, clusterID uuid.UUID, tokenHash []byte) (time.Time, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("begin enrollment: %w", err)
	}
	defer tx.Rollback()
	var id uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT c.id FROM clusters c JOIN memberships m ON m.workspace_id=c.workspace_id WHERE c.id=$1 AND c.workspace_id=$2 AND m.user_id=$3 AND m.role IN ('owner','admin') FOR UPDATE OF c`, clusterID, workspaceID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, ErrNotFound
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("authorize enrollment: %w", err)
	}
	var expires time.Time
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_registration_tokens(cluster_id,token_hash,expires_at) VALUES ($1,$2,clock_timestamp()+interval '10 minutes') ON CONFLICT (cluster_id) DO UPDATE SET token_hash=EXCLUDED.token_hash,expires_at=EXCLUDED.expires_at,created_at=clock_timestamp() RETURNING expires_at`, id, tokenHash).Scan(&expires)
	if err != nil {
		return time.Time{}, fmt.Errorf("save registration token: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return time.Time{}, fmt.Errorf("commit registration token: %w", err)
	}
	return expires, nil
}

// EnrollAgent atomically consumes an unexpired token and rotates the cluster's
// agent credential. Only token and credential hashes are stored.
func EnrollAgent(ctx context.Context, db *sql.DB, tokenHash, credentialHash []byte) (uuid.UUID, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, fmt.Errorf("begin enrollment: %w", err)
	}
	defer tx.Rollback()
	var clusterID uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT cluster_id FROM agent_registration_tokens WHERE token_hash=$1 AND expires_at>clock_timestamp()`, tokenHash).Scan(&clusterID)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("find registration token: %w", err)
	}
	// The same lock order as issuance avoids races and deadlocks with reissue.
	var locked uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT id FROM clusters WHERE id=$1 FOR UPDATE`, clusterID).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("lock cluster: %w", err)
	}
	err = tx.QueryRowContext(ctx, `DELETE FROM agent_registration_tokens WHERE cluster_id=$1 AND token_hash=$2 AND expires_at>clock_timestamp() RETURNING cluster_id`, clusterID, tokenHash).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("consume registration token: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agents(cluster_id,credential_hash) VALUES ($1,$2) ON CONFLICT (cluster_id) DO UPDATE SET credential_hash=EXCLUDED.credential_hash,registered_at=now(),last_seen_at=NULL`, clusterID, credentialHash)
	if err != nil {
		return uuid.Nil, fmt.Errorf("save agent credential: %w", err)
	}
	// A newly enrolled agent could belong to a different physical cluster. Never
	// present the previous agent's snapshot as the new agent's data.
	if _, err = tx.ExecContext(ctx, `DELETE FROM agent_cluster_summaries WHERE cluster_id=$1`, clusterID); err != nil {
		return uuid.Nil, fmt.Errorf("clear previous summary: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM agent_cluster_documents WHERE cluster_id=$1`, clusterID); err != nil {
		return uuid.Nil, fmt.Errorf("clear previous documents: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return uuid.Nil, fmt.Errorf("commit enrollment: %w", err)
	}
	return clusterID, nil
}

// AgentHeartbeat derives the cluster exclusively from its credential.
func AgentHeartbeat(ctx context.Context, db *sql.DB, credentialHash []byte) (uuid.UUID, error) {
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `UPDATE agents SET last_seen_at=now() WHERE credential_hash=$1 RETURNING cluster_id`, credentialHash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("record heartbeat: %w", err)
	}
	return id, nil
}

// RevokeAgent revokes both a pending token and the current agent credential.
func RevokeAgent(ctx context.Context, db *sql.DB, userID, workspaceID, clusterID uuid.UUID) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin revocation: %w", err)
	}
	defer tx.Rollback()
	var id uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT c.id FROM clusters c JOIN memberships m ON m.workspace_id=c.workspace_id WHERE c.id=$1 AND c.workspace_id=$2 AND m.user_id=$3 AND m.role IN ('owner','admin') FOR UPDATE OF c`, clusterID, workspaceID, userID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("authorize revocation: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM agent_registration_tokens WHERE cluster_id=$1`, id); err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM agents WHERE cluster_id=$1`, id); err != nil {
		return fmt.Errorf("revoke agent: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit revocation: %w", err)
	}
	return nil
}
