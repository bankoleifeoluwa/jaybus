package service

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

type SettingsService struct{ *Deps }

type Settings struct {
	CompanyName                  string  `json:"company_name"`
	CompanyTagline               string  `json:"company_tagline"`
	BrandColor                   string  `json:"brand_color"`
	PortalPollSeconds            int     `json:"portal_poll_seconds"`
	PMCanCreateProjects          bool    `json:"pm_can_create_projects"`
	SignificantProgressThreshold float64 `json:"significant_progress_threshold"`
	MaxProgressAdjustment        float64 `json:"max_progress_adjustment"`
}

// PublicSettings is the subset safe for unauthenticated pages (login, portal branding).
type PublicSettings struct {
	CompanyName       string `json:"company_name"`
	CompanyTagline    string `json:"company_tagline"`
	BrandColor        string `json:"brand_color"`
	PortalPollSeconds int    `json:"portal_poll_seconds"`
	// EmailEnabled is false when no SMTP server is configured, so the UI can say emails will not be sent.
	EmailEnabled bool `json:"email_enabled"`
}

func (s *SettingsService) Load(ctx context.Context, q database.DBTX) (*Settings, error) {
	rows, err := q.Query(ctx, `SELECT key, value FROM system_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var v json.RawMessage
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		m[k] = v
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	st := &Settings{CompanyName: "Company", BrandColor: "#1d4ed8", PortalPollSeconds: 45, PMCanCreateProjects: true, SignificantProgressThreshold: 10, MaxProgressAdjustment: 20}
	get := func(k string, dst any) {
		if raw, ok := m[k]; ok {
			_ = json.Unmarshal(raw, dst)
		}
	}
	get("company_name", &st.CompanyName)
	get("company_tagline", &st.CompanyTagline)
	get("brand_color", &st.BrandColor)
	get("portal_poll_seconds", &st.PortalPollSeconds)
	get("pm_can_create_projects", &st.PMCanCreateProjects)
	get("significant_progress_threshold", &st.SignificantProgressThreshold)
	get("max_progress_adjustment", &st.MaxProgressAdjustment)
	return st, nil
}

func (s *SettingsService) Get(ctx context.Context) (*Settings, error) { return s.Load(ctx, s.DB) }

func (s *SettingsService) Public(ctx context.Context) (*PublicSettings, error) {
	st, err := s.Load(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	return &PublicSettings{CompanyName: st.CompanyName, CompanyTagline: st.CompanyTagline, BrandColor: st.BrandColor, PortalPollSeconds: st.PortalPollSeconds, EmailEnabled: s.Cfg.EmailEnabled()}, nil
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *SettingsService) Update(ctx context.Context, actor models.Actor, in map[string]json.RawMessage) (*Settings, error) {
	if err := requireRole(actor, models.RoleSuperAdmin); err != nil {
		return nil, err
	}
	var out *Settings
	err := s.tx(ctx, func(tx pgx.Tx) error {
		before, err := s.Load(ctx, tx)
		if err != nil {
			return err
		}
		next := *before
		v := httpx.NewValidator()
		for k, raw := range in {
			var err error
			switch k {
			case "company_name":
				err = json.Unmarshal(raw, &next.CompanyName)
				next.CompanyName = strings.TrimSpace(next.CompanyName)
				v.Required(k, next.CompanyName)
			case "company_tagline":
				err = json.Unmarshal(raw, &next.CompanyTagline)
			case "brand_color":
				err = json.Unmarshal(raw, &next.BrandColor)
				v.Check(hexColor.MatchString(next.BrandColor), k, "must be a hex colour like #1d4ed8")
			case "portal_poll_seconds":
				err = json.Unmarshal(raw, &next.PortalPollSeconds)
				v.Check(next.PortalPollSeconds >= 15 && next.PortalPollSeconds <= 600, k, "must be between 15 and 600")
			case "pm_can_create_projects":
				err = json.Unmarshal(raw, &next.PMCanCreateProjects)
			case "significant_progress_threshold":
				err = json.Unmarshal(raw, &next.SignificantProgressThreshold)
				v.Check(next.SignificantProgressThreshold >= 1 && next.SignificantProgressThreshold <= 100, k, "must be between 1 and 100")
			case "max_progress_adjustment":
				err = json.Unmarshal(raw, &next.MaxProgressAdjustment)
				v.Check(next.MaxProgressAdjustment >= 0 && next.MaxProgressAdjustment <= 50, k, "must be between 0 and 50")
			default:
				v.Check(false, k, "unknown setting")
			}
			if err != nil {
				v.Check(false, k, "has an invalid type")
			}
		}
		if err := v.Err(); err != nil {
			return err
		}
		values := map[string]any{
			"company_name": next.CompanyName, "company_tagline": next.CompanyTagline, "brand_color": next.BrandColor,
			"portal_poll_seconds": next.PortalPollSeconds, "pm_can_create_projects": next.PMCanCreateProjects,
			"significant_progress_threshold": next.SignificantProgressThreshold, "max_progress_adjustment": next.MaxProgressAdjustment,
		}
		for k, val := range values {
			b, _ := json.Marshal(val)
			if _, err := tx.Exec(ctx, `INSERT INTO system_settings (key, value, updated_by, updated_at) VALUES ($1,$2,$3,now())
				ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_by=EXCLUDED.updated_by, updated_at=now()`, k, b, actor.ID); err != nil {
				return err
			}
		}
		out = &next
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "settings.updated", EntityType: "settings", Before: before, After: next})
	})
	return out, err
}

// AuditService exposes the audit log (read-only).
type AuditService struct{ *Deps }

func (s *AuditService) List(ctx context.Context, actor models.Actor, entityType string, p httpx.Page) ([]models.ActivityLog, int, error) {
	if err := requireRole(actor, models.RoleSuperAdmin); err != nil {
		return nil, 0, err
	}
	return repository.ListActivity(ctx, s.DB, nil, entityType, p.Size, p.Offset())
}
