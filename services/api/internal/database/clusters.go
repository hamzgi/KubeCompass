package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrNotFound = errors.New("workspace not found or insufficient permissions")
var ErrConflict = errors.New("cluster name already exists")
var ErrInvalid = errors.New("invalid cluster name")

type RegisteredCluster struct {
	ID              uuid.UUID  `json:"id"`
	Name            string     `json:"name"`
	CreatedAt       time.Time  `json:"createdAt"`
	AgentRegistered bool       `json:"agentRegistered"`
	LastSeenAt      *time.Time `json:"lastSeenAt"`
}

// ListClusters checks membership before returning workspace-scoped records.
func ListClusters(ctx context.Context, db *sql.DB, userID, workspaceID uuid.UUID) ([]RegisteredCluster, error) {
	var member bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM memberships WHERE workspace_id=$1 AND user_id=$2)`, workspaceID, userID).Scan(&member); err != nil {
		return nil, fmt.Errorf("check membership: %w", err)
	}
	if !member {
		return nil, ErrNotFound
	}
	rows, err := db.QueryContext(ctx, `SELECT c.id,c.name,c.created_at,(a.cluster_id IS NOT NULL),a.last_seen_at FROM clusters c JOIN memberships m ON m.workspace_id=c.workspace_id LEFT JOIN agents a ON a.cluster_id=c.id WHERE c.workspace_id=$1 AND m.user_id=$2 ORDER BY c.created_at,c.id`, workspaceID, userID)
	if err != nil {
		return nil, fmt.Errorf("list clusters: %w", err)
	}
	defer rows.Close()
	items := make([]RegisteredCluster, 0)
	for rows.Next() {
		var c RegisteredCluster
		if err := rows.Scan(&c.ID, &c.Name, &c.CreatedAt, &c.AgentRegistered, &c.LastSeenAt); err != nil {
			return nil, fmt.Errorf("scan clusters: %w", err)
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read clusters: %w", err)
	}
	return items, nil
}

// CreateCluster authorizes in the INSERT itself, limiting mutations to owners and admins.
func CreateCluster(ctx context.Context, db *sql.DB, userID, workspaceID uuid.UUID, name string) (RegisteredCluster, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 200 {
		return RegisteredCluster{}, ErrInvalid
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return RegisteredCluster{}, ErrInvalid
		}
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return RegisteredCluster{}, errors.New("generate cluster ID")
	}
	var c RegisteredCluster
	err = db.QueryRowContext(ctx, `INSERT INTO clusters(id,workspace_id,name) SELECT $1,$2,$3 WHERE EXISTS (SELECT 1 FROM memberships WHERE workspace_id=$2 AND user_id=$4 AND role IN ('owner','admin')) RETURNING id,name,created_at`, id, workspaceID, name, userID).Scan(&c.ID, &c.Name, &c.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "clusters_workspace_id_name_key" {
		return c, ErrConflict
	}
	if err != nil {
		return c, fmt.Errorf("create cluster: %w", err)
	}
	return c, nil
}
