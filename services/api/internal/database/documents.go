package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

func StoreAgentDocument(ctx context.Context, db *sql.DB, hash []byte, kind string, payload []byte) (uuid.UUID, error) {
	if kind != "topology" && kind != "security" {
		return uuid.Nil, ErrInvalid
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()
	var id, locked uuid.UUID
	err = tx.QueryRowContext(ctx, `SELECT cluster_id FROM agents WHERE credential_hash=$1`, hash).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("agent lookup: %w", err)
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM clusters WHERE id=$1 FOR UPDATE`, id).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT cluster_id FROM agents WHERE cluster_id=$1 AND credential_hash=$2 FOR UPDATE`, id, hash).Scan(&locked)
	if errors.Is(err, sql.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO agent_cluster_documents(cluster_id,kind,payload,received_at) VALUES($1,$2,$3::jsonb,clock_timestamp()) ON CONFLICT(cluster_id,kind) DO UPDATE SET payload=EXCLUDED.payload,received_at=EXCLUDED.received_at`, id, kind, string(payload))
	if err != nil {
		return uuid.Nil, err
	}
	if err = tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func ReadAgentDocument(ctx context.Context, db *sql.DB, userID, wid, cid uuid.UUID, kind string) (string, json.RawMessage, *time.Time, error) {
	if kind != "topology" && kind != "security" {
		return "", nil, nil, ErrInvalid
	}
	var name string
	var payload []byte
	var received sql.NullTime
	err := db.QueryRowContext(ctx, `SELECT c.name,d.payload,d.received_at FROM clusters c JOIN memberships m ON m.workspace_id=c.workspace_id LEFT JOIN agent_cluster_documents d ON d.cluster_id=c.id AND d.kind=$4 WHERE c.id=$1 AND c.workspace_id=$2 AND m.user_id=$3`, cid, wid, userID, kind).Scan(&name, &payload, &received)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil, ErrNotFound
	}
	if err != nil {
		return "", nil, nil, err
	}
	if !received.Valid {
		return name, nil, nil, nil
	}
	return name, json.RawMessage(payload), &received.Time, nil
}
