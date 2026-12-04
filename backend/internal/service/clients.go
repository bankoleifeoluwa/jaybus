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
)

type ClientService struct{ *Deps }

type ClientInput struct {
	Name         *string `json:"name"`
	ContactName  *string `json:"contact_name"`
	ContactEmail *string `json:"contact_email"`
	ContactPhone *string `json:"contact_phone"`
	Address      *string `json:"address"`
	Notes        *string `json:"notes"`
	IsActive     *bool   `json:"is_active"`
}

func (in ClientInput) apply(c *models.Client) error {
	if in.Name != nil {
		c.Name = strings.TrimSpace(*in.Name)
	}
	if in.ContactName != nil {
		c.ContactName = strings.TrimSpace(*in.ContactName)
	}
	if in.ContactEmail != nil {
		c.ContactEmail = strings.TrimSpace(*in.ContactEmail)
	}
	if in.ContactPhone != nil {
		c.ContactPhone = strings.TrimSpace(*in.ContactPhone)
	}
	if in.Address != nil {
		c.Address = *in.Address
	}
	if in.Notes != nil {
		c.Notes = *in.Notes
	}
	if in.IsActive != nil {
		c.IsActive = *in.IsActive
	}
	v := httpx.NewValidator()
	v.Required("name", c.Name)
	v.MaxLen("name", c.Name, 200)
	v.Email("contact_email", c.ContactEmail)
	v.MaxLen("notes", c.Notes, 5000)
	return v.Err()
}

func (s *ClientService) canManage(actor models.Actor) error {
	return requireRole(actor, models.RoleSuperAdmin, models.RoleProjectManager)
}

func (s *ClientService) List(ctx context.Context, actor models.Actor, search string, active *bool, p httpx.Page) ([]models.Client, int, error) {
	if err := s.canManage(actor); err != nil {
		return nil, 0, err
	}
	return repository.ListClients(ctx, s.DB, search, active, p.Size, p.Offset())
}

func (s *ClientService) Get(ctx context.Context, actor models.Actor, id uuid.UUID) (*models.Client, error) {
	if err := s.canManage(actor); err != nil {
		return nil, err
	}
	c, err := repository.ClientByID(ctx, s.DB, id)
	if err != nil {
		return nil, httpx.NotFound("Client")
	}
	return c, nil
}

func (s *ClientService) Create(ctx context.Context, actor models.Actor, in ClientInput) (*models.Client, error) {
	if err := s.canManage(actor); err != nil {
		return nil, err
	}
	c := &models.Client{IsActive: true, CreatedBy: &actor.ID}
	if err := in.apply(c); err != nil {
		return nil, err
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := repository.InsertClient(ctx, tx, c); err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.Conflict("A client with this name already exists")
			}
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "client.created", EntityType: "client", EntityID: &c.ID, After: c})
	})
	return c, err
}

func (s *ClientService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in ClientInput) (*models.Client, error) {
	if err := s.canManage(actor); err != nil {
		return nil, err
	}
	var out *models.Client
	err := s.tx(ctx, func(tx pgx.Tx) error {
		c, err := repository.ClientByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Client")
		}
		before := *c
		if err := in.apply(c); err != nil {
			return err
		}
		if err := repository.UpdateClient(ctx, tx, c); err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.Conflict("A client with this name already exists")
			}
			return err
		}
		out = c
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "client.updated", EntityType: "client", EntityID: &c.ID, Before: before, After: c})
	})
	return out, err
}
