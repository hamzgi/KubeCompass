package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Identity is supplied by a trusted, verified authentication provider, not a browser.
type Identity struct {
	Provider    string
	Subject     string
	DisplayName string
}

type User struct {
	ID          uuid.UUID
	DisplayName string
}

type Workspace struct {
	ID   uuid.UUID
	Name string
	Role string
}

// FindOrCreateUser creates a user and their first workspace as one transaction.
// It does not verify OAuth credentials; callers must do that before calling it.
func FindOrCreateUser(ctx context.Context, db *sql.DB, identity Identity) (User, bool, error) {
	identity.Provider = strings.TrimSpace(identity.Provider)
	identity.DisplayName = strings.TrimSpace(identity.DisplayName)
	if identity.Provider != "github" && identity.Provider != "google" {
		return User{}, false, errors.New("unsupported identity provider")
	}
	if strings.TrimSpace(identity.Subject) == "" || len(identity.Subject) > 255 || identity.DisplayName == "" || len([]rune(identity.DisplayName)) > 200 {
		return User{}, false, errors.New("invalid identity")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return User{}, false, fmt.Errorf("begin identity transaction: %w", err)
	}
	defer tx.Rollback()
	// Serialize only registrations for this identity. The unique constraint is a
	// second line of defense. No external calls occur while holding this lock.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 4982371))`, identity.Provider+":"+identity.Subject); err != nil {
		return User{}, false, fmt.Errorf("lock identity: %w", err)
	}
	var user User
	err = tx.QueryRowContext(ctx, `SELECT u.id, u.display_name FROM identities i JOIN users u ON u.id = i.user_id WHERE i.provider = $1 AND i.provider_subject = $2`, identity.Provider, identity.Subject).Scan(&user.ID, &user.DisplayName)
	if err == nil {
		if err = tx.Commit(); err != nil {
			return User{}, false, fmt.Errorf("commit identity lookup: %w", err)
		}
		return user, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, false, fmt.Errorf("lookup identity: %w", err)
	}
	user.ID, err = uuid.NewRandom()
	if err != nil {
		return User{}, false, errors.New("generate user ID")
	}
	identityID, err := uuid.NewRandom()
	if err != nil {
		return User{}, false, errors.New("generate identity ID")
	}
	workspaceID, err := uuid.NewRandom()
	if err != nil {
		return User{}, false, errors.New("generate workspace ID")
	}
	user.DisplayName = identity.DisplayName
	if _, err = tx.ExecContext(ctx, `INSERT INTO users (id, display_name) VALUES ($1, $2)`, user.ID, user.DisplayName); err != nil {
		return User{}, false, fmt.Errorf("create user: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO identities (id, user_id, provider, provider_subject) VALUES ($1, $2, $3, $4)`, identityID, user.ID, identity.Provider, identity.Subject); err != nil {
		return User{}, false, fmt.Errorf("create identity: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workspaces (id, name) VALUES ($1, $2)`, workspaceID, "내 워크스페이스"); err != nil {
		return User{}, false, fmt.Errorf("create workspace: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO memberships (workspace_id, user_id, role) VALUES ($1, $2, 'owner')`, workspaceID, user.ID); err != nil {
		return User{}, false, fmt.Errorf("create membership: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return User{}, false, fmt.Errorf("commit new user: %w", err)
	}
	return user, true, nil
}

// ListWorkspaces limits its query to the authenticated user's memberships.
// The caller is responsible for obtaining userID from a verified server-side session.
func ListWorkspaces(ctx context.Context, db *sql.DB, userID uuid.UUID) ([]Workspace, error) {
	if userID == uuid.Nil {
		return nil, errors.New("user ID is required")
	}
	rows, err := db.QueryContext(ctx, `SELECT w.id, w.name, m.role FROM memberships m JOIN workspaces w ON w.id = m.workspace_id WHERE m.user_id = $1 ORDER BY w.created_at, w.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	defer rows.Close()
	workspaces := make([]Workspace, 0)
	for rows.Next() {
		var w Workspace
		if err := rows.Scan(&w.ID, &w.Name, &w.Role); err != nil {
			return nil, fmt.Errorf("read workspace: %w", err)
		}
		workspaces = append(workspaces, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read workspaces: %w", err)
	}
	return workspaces, nil
}
