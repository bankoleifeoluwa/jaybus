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

// ContactInput is one contact person. Contacts are optional; the first in the list is the primary contact.
type ContactInput struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

const maxContacts = 20

var errNoContacts = httpx.Unprocessable("VALIDATION_FAILED", "A client needs at least one contact person",
	map[string]any{"contacts": "at least one contact person is required"})

type ClientInput struct {
	Name     *string `json:"name"`
	Address  *string `json:"address"`
	Notes    *string `json:"notes"`
	IsActive *bool   `json:"is_active"`
	// Contacts is required on create (at least one). On update it replaces the full list when present
	// (an empty list is rejected); omitted = unchanged.
	Contacts *[]ContactInput `json:"contacts"`
}

func (in ClientInput) apply(c *models.Client) error {
	if in.Name != nil {
		c.Name = strings.TrimSpace(*in.Name)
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
	v.MaxLen("notes", c.Notes, 5000)
	return v.Err()
}

// cleanContacts validates and normalises the contact list.
func cleanContacts(in []ContactInput) ([]models.ClientContact, error) {
	if len(in) == 0 {
		return nil, errNoContacts
	}
	if len(in) > maxContacts {
		return nil, httpx.Unprocessable("VALIDATION_FAILED", "Too many contacts", map[string]any{"contacts": "at most 20 contact persons"})
	}
	out := make([]models.ClientContact, 0, len(in))
	v := httpx.NewValidator()
	for i, k := range in {
		field := func(n string) string { return "contacts[" + itoa(i) + "]." + n }
		c := models.ClientContact{Name: strings.TrimSpace(k.Name), Role: strings.TrimSpace(k.Role), Email: strings.TrimSpace(k.Email), Phone: strings.TrimSpace(k.Phone), IsPrimary: i == 0, Position: i}
		v.Required(field("name"), c.Name)
		v.MaxLen(field("name"), c.Name, 200)
		v.MaxLen(field("role"), c.Role, 200)
		v.MaxLen(field("phone"), c.Phone, 50)
		v.Email(field("email"), c.Email)
		out = append(out, c)
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	return out, nil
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
	if c.Contacts, err = repository.ListContacts(ctx, s.DB, id); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *ClientService) Create(ctx context.Context, actor models.Actor, in ClientInput) (*models.Client, error) {
	if err := s.canManage(actor); err != nil {
		return nil, err
	}
	c := &models.Client{IsActive: true, CreatedBy: &actor.ID, Contacts: []models.ClientContact{}}
	if err := in.apply(c); err != nil {
		return nil, err
	}
	var raw []ContactInput
	if in.Contacts != nil {
		raw = *in.Contacts
	}
	contacts, err := cleanContacts(raw) // rejects a missing or empty list
	if err != nil {
		return nil, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := repository.InsertClient(ctx, tx, c); err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.Conflict("A client with this name already exists")
			}
			return err
		}
		if err := repository.ReplaceContacts(ctx, tx, c.ID, contacts); err != nil {
			return err
		}
		c.Contacts, c.ContactCount = contacts, len(contacts)
		c.ContactName, c.ContactEmail, c.ContactPhone = contacts[0].Name, contacts[0].Email, contacts[0].Phone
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
		if c.Contacts, err = repository.ListContacts(ctx, tx, id); err != nil {
			return err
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
		if in.Contacts == nil && len(c.Contacts) == 0 {
			return errNoContacts // older client without any contact: one must be added when it is edited
		}
		if in.Contacts != nil {
			contacts, err := cleanContacts(*in.Contacts)
			if err != nil {
				return err
			}
			if err := repository.ReplaceContacts(ctx, tx, id, contacts); err != nil {
				return err
			}
			c.Contacts, c.ContactCount = contacts, len(contacts)
			c.ContactName, c.ContactEmail, c.ContactPhone = contacts[0].Name, contacts[0].Email, contacts[0].Phone
		}
		out = c
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "client.updated", EntityType: "client", EntityID: &c.ID, Before: before, After: c})
	})
	return out, err
}
