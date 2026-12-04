package service

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/security"
)

type SharingService struct{ *Deps }

type ShareLinkInput struct {
	Label                *string    `json:"label"`
	Password             *string    `json:"password"`
	ClearPassword        bool       `json:"clear_password"`
	ExpiresAt            *time.Time `json:"expires_at"`
	ClearExpiry          bool       `json:"clear_expiry"`
	CanViewOverview      *bool      `json:"can_view_overview"`
	CanViewSchedule      *bool      `json:"can_view_schedule"`
	CanViewMilestones    *bool      `json:"can_view_milestones"`
	CanViewUpdates       *bool      `json:"can_view_updates"`
	CanViewDocuments     *bool      `json:"can_view_documents"`
	CanViewPhotos        *bool      `json:"can_view_photos"`
	CanViewReports       *bool      `json:"can_view_reports"`
	CanViewBudget        *bool      `json:"can_view_budget"`
	CanApproveMilestones *bool      `json:"can_approve_milestones"`
	NotifyEmail          *string    `json:"notify_email"`
	NotifyMilestones     *bool      `json:"notify_milestones"`
	NotifyProgress       *bool      `json:"notify_progress"`
	NotifyDelays         *bool      `json:"notify_delays"`
	NotifyReports        *bool      `json:"notify_reports"`
	NotifyDocuments      *bool      `json:"notify_documents"`
	NotifyUpdates        *bool      `json:"notify_updates"`
}

// CreatedLink is returned exactly once; the raw token is never stored or returned again.
type CreatedLink struct {
	Link  *models.ShareLink `json:"link"`
	Token string            `json:"token"`
	URL   string            `json:"url"`
}

func setBool(dst *bool, src *bool) {
	if src != nil {
		*dst = *src
	}
}

func (s *SharingService) apply(l *models.ShareLink, in ShareLinkInput) error {
	v := httpx.NewValidator()
	if in.Label != nil {
		l.Label = strings.TrimSpace(*in.Label)
		v.MaxLen("label", l.Label, 200)
	}
	if in.ClearPassword {
		l.PasswordHash = nil
	} else if in.Password != nil && *in.Password != "" {
		if len(*in.Password) < 8 || len(*in.Password) > 128 {
			v.Check(false, "password", "must be 8–128 characters")
		} else {
			h, err := security.HashPassword(*in.Password)
			if err != nil {
				return err
			}
			l.PasswordHash = &h
		}
	}
	if in.ClearExpiry {
		l.ExpiresAt = nil
	} else if in.ExpiresAt != nil {
		t := in.ExpiresAt.UTC()
		v.Check(t.After(s.now()), "expires_at", "must be in the future")
		l.ExpiresAt = &t
	}
	setBool(&l.CanViewOverview, in.CanViewOverview)
	setBool(&l.CanViewSchedule, in.CanViewSchedule)
	setBool(&l.CanViewMilestones, in.CanViewMilestones)
	setBool(&l.CanViewUpdates, in.CanViewUpdates)
	setBool(&l.CanViewDocuments, in.CanViewDocuments)
	setBool(&l.CanViewPhotos, in.CanViewPhotos)
	setBool(&l.CanViewReports, in.CanViewReports)
	setBool(&l.CanViewBudget, in.CanViewBudget)
	setBool(&l.CanApproveMilestones, in.CanApproveMilestones)
	if in.NotifyEmail != nil {
		l.NotifyEmail = strings.TrimSpace(*in.NotifyEmail)
		v.Email("notify_email", l.NotifyEmail)
	}
	setBool(&l.NotifyMilestones, in.NotifyMilestones)
	setBool(&l.NotifyProgress, in.NotifyProgress)
	setBool(&l.NotifyDelays, in.NotifyDelays)
	setBool(&l.NotifyReports, in.NotifyReports)
	setBool(&l.NotifyDocuments, in.NotifyDocuments)
	setBool(&l.NotifyUpdates, in.NotifyUpdates)
	if l.CanApproveMilestones && !l.CanViewMilestones {
		v.Check(false, "can_approve_milestones", "requires milestone visibility")
	}
	return v.Err()
}

func (s *SharingService) decorate(l *models.ShareLink) {
	l.HasPassword = l.PasswordHash != nil
	l.Active = l.RevokedAt == nil && (l.ExpiresAt == nil || l.ExpiresAt.After(s.now()))
}

func (s *SharingService) shareURL(token string) string { return s.Cfg.PublicBaseURL + "/share#" + token }

func linkAuditView(l *models.ShareLink) map[string]any {
	return map[string]any{"label": l.Label, "expires_at": l.ExpiresAt, "has_password": l.PasswordHash != nil,
		"overview": l.CanViewOverview, "schedule": l.CanViewSchedule, "milestones": l.CanViewMilestones, "updates": l.CanViewUpdates,
		"documents": l.CanViewDocuments, "photos": l.CanViewPhotos, "reports": l.CanViewReports, "budget": l.CanViewBudget,
		"approve": l.CanApproveMilestones, "notify_email": l.NotifyEmail}
}

func (s *SharingService) List(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.ShareLink, error) {
	pa, err := requireView(ctx, s.DB, actor, projectID)
	if err != nil {
		return nil, err
	}
	if !pa.CanManage {
		return nil, httpx.ErrForbidden
	}
	links, err := repository.ListLinks(ctx, s.DB, projectID)
	for i := range links {
		s.decorate(&links[i])
	}
	return links, err
}

func (s *SharingService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, in ShareLinkInput) (*CreatedLink, error) {
	token, err := security.NewToken()
	if err != nil {
		return nil, err
	}
	l := &models.ShareLink{ProjectID: projectID, TokenHash: s.Hasher.Hash(token), CreatedBy: actor.ID,
		CanViewOverview: true, CanViewSchedule: true, CanViewMilestones: true, CanViewUpdates: true, CanViewDocuments: true,
		CanViewPhotos: true, CanViewReports: true, CanViewBudget: false,
		NotifyMilestones: true, NotifyProgress: true, NotifyDelays: true, NotifyReports: true, NotifyDocuments: true, NotifyUpdates: true}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		if err := s.apply(l, in); err != nil {
			return err
		}
		if err := repository.InsertLink(ctx, tx, l); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "share_link.created", EntityType: "share_link", EntityID: &l.ID, ProjectID: &projectID, After: linkAuditView(l)})
	})
	if err != nil {
		return nil, err
	}
	s.decorate(l)
	return &CreatedLink{Link: l, Token: token, URL: s.shareURL(token)}, nil
}

func (s *SharingService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in ShareLinkInput) (*models.ShareLink, error) {
	var out *models.ShareLink
	err := s.tx(ctx, func(tx pgx.Tx) error {
		l, err := repository.LinkByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Share link")
		}
		if _, err := requireManage(ctx, tx, actor, l.ProjectID); err != nil {
			return err
		}
		if l.RevokedAt != nil {
			return httpx.Conflict("Revoked links cannot be modified; create a new link")
		}
		before := linkAuditView(l)
		if err := s.apply(l, in); err != nil {
			return err
		}
		if err := repository.UpdateLink(ctx, tx, l); err != nil {
			return err
		}
		if in.Password != nil && *in.Password != "" {
			// A new password invalidates sessions opened with the old one.
			if err := repository.RevokeLinkSessions(ctx, tx, l.ID); err != nil {
				return err
			}
		}
		out = l
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "share_link.updated", EntityType: "share_link", EntityID: &l.ID, ProjectID: &l.ProjectID, Before: before, After: linkAuditView(l)})
	})
	if out != nil {
		s.decorate(out)
	}
	return out, err
}

// Revoke immediately disables the link and every session opened through it.
func (s *SharingService) Revoke(ctx context.Context, actor models.Actor, id uuid.UUID) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		l, err := repository.LinkByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Share link")
		}
		pa, err := requireView(ctx, tx, actor, l.ProjectID)
		if err != nil {
			return err
		}
		if !pa.CanManage {
			return httpx.ErrForbidden
		}
		if l.RevokedAt != nil {
			return nil
		}
		if err := repository.RevokeLink(ctx, tx, id, actor.ID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "share_link.revoked", EntityType: "share_link", EntityID: &id, ProjectID: &l.ProjectID, Before: linkAuditView(l)})
	})
}

// Regenerate issues a new token for the same link settings; the old token and its sessions stop working.
func (s *SharingService) Regenerate(ctx context.Context, actor models.Actor, id uuid.UUID) (*CreatedLink, error) {
	token, err := security.NewToken()
	if err != nil {
		return nil, err
	}
	var out *models.ShareLink
	err = s.tx(ctx, func(tx pgx.Tx) error {
		l, err := repository.LinkByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Share link")
		}
		if _, err := requireManage(ctx, tx, actor, l.ProjectID); err != nil {
			return err
		}
		if l.RevokedAt != nil {
			return httpx.Conflict("Revoked links cannot be regenerated; create a new link")
		}
		l.TokenHash = s.Hasher.Hash(token)
		if err := repository.UpdateLink(ctx, tx, l); err != nil {
			return err
		}
		if err := repository.RevokeLinkSessions(ctx, tx, l.ID); err != nil {
			return err
		}
		out = l
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "share_link.regenerated", EntityType: "share_link", EntityID: &l.ID, ProjectID: &l.ProjectID})
	})
	if err != nil {
		return nil, err
	}
	s.decorate(out)
	return &CreatedLink{Link: out, Token: token, URL: s.shareURL(token)}, nil
}

func (s *SharingService) AccessLogs(ctx context.Context, actor models.Actor, id uuid.UUID) ([]models.AccessLog, error) {
	l, err := repository.LinkByID(ctx, s.DB, id)
	if err != nil {
		return nil, httpx.NotFound("Share link")
	}
	pa, err := requireView(ctx, s.DB, actor, l.ProjectID)
	if err != nil {
		return nil, err
	}
	if !pa.CanManage {
		return nil, httpx.ErrForbidden
	}
	return repository.ListAccessLogs(ctx, s.DB, id, 200)
}
