package service

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/security"
)

type UserService struct{ *Deps }

type UserInput struct {
	Email    *string `json:"email"`
	FullName *string `json:"full_name"`
	Role     *string `json:"role"`
	JobTitle *string `json:"job_title"`
	Phone    *string `json:"phone"`
	IsActive *bool   `json:"is_active"`
	Password *string `json:"password"`
}

func (s *UserService) List(ctx context.Context, actor models.Actor, f repository.UserFilter) ([]models.User, int, error) {
	// Managers need the directory to assign work; staff do not.
	if err := requireRole(actor, models.RoleSuperAdmin, models.RoleProjectManager); err != nil {
		return nil, 0, err
	}
	return repository.ListUsers(ctx, s.DB, f)
}

func (s *UserService) Get(ctx context.Context, actor models.Actor, id uuid.UUID) (*models.User, error) {
	if actor.ID != id {
		if err := requireRole(actor, models.RoleSuperAdmin, models.RoleProjectManager); err != nil {
			return nil, err
		}
	}
	return repository.UserByID(ctx, s.DB, id)
}

func (s *UserService) Create(ctx context.Context, actor models.Actor, in UserInput) (*models.User, error) {
	if err := requireRole(actor, models.RoleSuperAdmin); err != nil {
		return nil, err
	}
	u := &models.User{IsActive: true}
	v := httpx.NewValidator()
	u.Email = strings.TrimSpace(deref(in.Email))
	u.FullName = strings.TrimSpace(deref(in.FullName))
	u.Role = deref(in.Role)
	u.JobTitle = deref(in.JobTitle)
	u.Phone = deref(in.Phone)
	if in.IsActive != nil {
		u.IsActive = *in.IsActive
	}
	v.Required("email", u.Email)
	v.Email("email", u.Email)
	v.Required("full_name", u.FullName)
	v.MaxLen("full_name", u.FullName, 200)
	v.OneOf("role", u.Role, models.Roles...)
	pw := deref(in.Password)
	if msg := security.ValidatePasswordStrength(pw); msg != "" {
		v.Check(false, "password", msg)
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	hash, err := security.HashPassword(pw)
	if err != nil {
		return nil, err
	}
	u.PasswordHash = hash
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := repository.InsertUser(ctx, tx, u); err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.Conflict("A user with this email already exists")
			}
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "user.created", EntityType: "user", EntityID: &u.ID,
			After: map[string]any{"email": u.Email, "full_name": u.FullName, "role": u.Role}})
	})
	return u, err
}

func (s *UserService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in UserInput) (*models.User, error) {
	if err := requireRole(actor, models.RoleSuperAdmin); err != nil {
		return nil, err
	}
	var out *models.User
	err := s.tx(ctx, func(tx pgx.Tx) error {
		u, err := repository.UserByID(ctx, tx, id)
		if err != nil {
			return err
		}
		before := map[string]any{"email": u.Email, "full_name": u.FullName, "role": u.Role, "is_active": u.IsActive, "job_title": u.JobTitle}
		v := httpx.NewValidator()
		if in.Email != nil {
			u.Email = strings.TrimSpace(*in.Email)
			v.Required("email", u.Email)
			v.Email("email", u.Email)
		}
		if in.FullName != nil {
			u.FullName = strings.TrimSpace(*in.FullName)
			v.Required("full_name", u.FullName)
		}
		if in.Role != nil {
			v.OneOf("role", *in.Role, models.Roles...)
			u.Role = *in.Role
		}
		if in.JobTitle != nil {
			u.JobTitle = *in.JobTitle
		}
		if in.Phone != nil {
			u.Phone = *in.Phone
		}
		if in.IsActive != nil {
			u.IsActive = *in.IsActive
		}
		passwordReset := false
		if in.Password != nil && *in.Password != "" {
			if msg := security.ValidatePasswordStrength(*in.Password); msg != "" {
				v.Check(false, "password", msg)
			} else {
				h, err := security.HashPassword(*in.Password)
				if err != nil {
					return err
				}
				u.PasswordHash, passwordReset = h, true
			}
		}
		if err := v.Err(); err != nil {
			return err
		}
		if id == actor.ID && (!u.IsActive || u.Role != models.RoleSuperAdmin) {
			return httpx.Conflict("You cannot deactivate or demote your own account")
		}
		if err := repository.UpdateUser(ctx, tx, u); err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.Conflict("A user with this email already exists")
			}
			return err
		}
		if n, err := repository.CountActiveAdmins(ctx, tx); err != nil {
			return err
		} else if n == 0 {
			return httpx.Conflict("At least one active administrator is required")
		}
		if !u.IsActive || passwordReset {
			if err := repository.RevokeUserSessions(ctx, tx, u.ID, nil); err != nil {
				return err
			}
		}
		after := map[string]any{"email": u.Email, "full_name": u.FullName, "role": u.Role, "is_active": u.IsActive, "job_title": u.JobTitle}
		if passwordReset {
			after["password_reset"] = true
		}
		out = u
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "user.updated", EntityType: "user", EntityID: &u.ID, Before: before, After: after})
	})
	return out, err
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
