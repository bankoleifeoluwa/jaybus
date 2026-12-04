package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
)

// Access policy. Centralised so that every service applies identical rules.

type projectAccess struct {
	ProjectID uuid.UUID
	ManagerID *uuid.UUID
	Status    string
	Archived  bool
	CanView   bool
	CanManage bool
}

// loadAccess determines what the actor may do on a project.
func loadAccess(ctx context.Context, q database.DBTX, actor models.Actor, projectID uuid.UUID) (*projectAccess, error) {
	pa := &projectAccess{ProjectID: projectID}
	var isMember, hasTask bool
	err := q.QueryRow(ctx, `SELECT p.manager_id, p.status, p.archived_at IS NOT NULL,
			EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id = $2),
			EXISTS (SELECT 1 FROM tasks t WHERE t.project_id = p.id AND t.assignee_id = $2)
		FROM projects p WHERE p.id = $1`, projectID, actor.ID).Scan(&pa.ManagerID, &pa.Status, &pa.Archived, &isMember, &hasTask)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("Project")
	}
	if err != nil {
		return nil, err
	}
	isManager := pa.ManagerID != nil && *pa.ManagerID == actor.ID
	switch actor.Role {
	case models.RoleSuperAdmin:
		pa.CanView, pa.CanManage = true, true
	case models.RoleProjectManager:
		pa.CanView = isManager || isMember || hasTask
		pa.CanManage = isManager
	default:
		pa.CanView = isMember || hasTask
	}
	return pa, nil
}

// requireView returns 404 (not 403) when the actor cannot see the project to avoid leaking existence.
func requireView(ctx context.Context, q database.DBTX, actor models.Actor, projectID uuid.UUID) (*projectAccess, error) {
	pa, err := loadAccess(ctx, q, actor, projectID)
	if err != nil {
		return nil, err
	}
	if !pa.CanView {
		return nil, httpx.NotFound("Project")
	}
	return pa, nil
}

// requireManage requires management rights and rejects writes to archived projects.
func requireManage(ctx context.Context, q database.DBTX, actor models.Actor, projectID uuid.UUID) (*projectAccess, error) {
	pa, err := requireView(ctx, q, actor, projectID)
	if err != nil {
		return nil, err
	}
	if !pa.CanManage {
		return nil, httpx.Forbidden("Only the project manager or an administrator can perform this action")
	}
	if pa.Archived {
		return nil, httpx.Conflict("Project is archived; unarchive it before making changes")
	}
	return pa, nil
}

// visibleProjectsFilter returns a SQL predicate (using parameter $n for the actor ID) restricting projects to those visible.
func visibleProjectsSQL(actor models.Actor, param string) string {
	if actor.IsAdmin() {
		return "TRUE"
	}
	return "(p.manager_id = " + param + " OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.user_id = " + param +
		") OR EXISTS (SELECT 1 FROM tasks t WHERE t.project_id = p.id AND t.assignee_id = " + param + "))"
}

func requireRole(actor models.Actor, roles ...string) error {
	for _, r := range roles {
		if actor.Role == r {
			return nil
		}
	}
	return httpx.ErrForbidden
}
