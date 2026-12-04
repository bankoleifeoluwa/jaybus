package service

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

// ---------------------------------------------------------------------------
// Project updates
// ---------------------------------------------------------------------------

type UpdateService struct {
	*Deps
	progress *ProgressService
}

type UpdateInput struct {
	Title               *string      `json:"title"`
	Summary             *string      `json:"summary"`
	PeriodStart         *models.Date `json:"period_start"`
	PeriodEnd           *models.Date `json:"period_end"`
	CompletedActivities *string      `json:"completed_activities"`
	OngoingActivities   *string      `json:"ongoing_activities"`
	UpcomingActivities  *string      `json:"upcoming_activities"`
	Challenges          *string      `json:"challenges"`
	CorrectiveActions   *string      `json:"corrective_actions"`
	ClientVisible       *bool        `json:"client_visible"`
	PhotoIDs            *[]uuid.UUID `json:"photo_ids"`
	Publish             bool         `json:"publish"`
}

func (in UpdateInput) apply(u *models.ProjectUpdate) error {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	set(&u.Title, in.Title)
	set(&u.Summary, in.Summary)
	set(&u.CompletedActivities, in.CompletedActivities)
	set(&u.OngoingActivities, in.OngoingActivities)
	set(&u.UpcomingActivities, in.UpcomingActivities)
	set(&u.Challenges, in.Challenges)
	set(&u.CorrectiveActions, in.CorrectiveActions)
	if in.PeriodStart != nil {
		u.PeriodStart = *in.PeriodStart
	}
	if in.PeriodEnd != nil {
		u.PeriodEnd = *in.PeriodEnd
	}
	if in.ClientVisible != nil {
		u.ClientVisible = *in.ClientVisible
	}
	v := httpx.NewValidator()
	v.Required("title", u.Title)
	v.MaxLen("title", u.Title, 300)
	v.Check(!u.PeriodStart.IsZero(), "period_start", "is required")
	v.Check(!u.PeriodEnd.IsZero(), "period_end", "is required")
	if !u.PeriodStart.IsZero() && !u.PeriodEnd.IsZero() {
		v.Check(!u.PeriodEnd.Before(u.PeriodStart), "period_end", "must be on or after the period start")
	}
	for k, val := range map[string]string{"summary": u.Summary, "completed_activities": u.CompletedActivities, "ongoing_activities": u.OngoingActivities,
		"upcoming_activities": u.UpcomingActivities, "challenges": u.Challenges, "corrective_actions": u.CorrectiveActions} {
		v.MaxLen(k, val, 10000)
	}
	return v.Err()
}

func (s *UpdateService) withPhotos(ctx context.Context, ups []models.ProjectUpdate) error {
	if len(ups) == 0 {
		return nil
	}
	docs, err := repository.ListDocuments(ctx, s.DB, repository.DocumentFilter{ProjectID: ups[0].ProjectID, ImagesOnly: true})
	if err != nil {
		return err
	}
	byID := map[uuid.UUID]models.Document{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	for i := range ups {
		ups[i].Photos = []models.Document{}
		for _, id := range ups[i].PhotoIDs {
			if d, ok := byID[id]; ok {
				if u, err := s.Store.PresignGet(ctx, d.StorageKey, 15*time.Minute, d.OriginalFilename, true); err == nil {
					d.PreviewURL = u
				}
				ups[i].Photos = append(ups[i].Photos, d)
			}
		}
	}
	return nil
}

func (s *UpdateService) List(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.ProjectUpdate, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	ups, err := repository.ListUpdates(ctx, s.DB, projectID, false)
	if err != nil {
		return nil, err
	}
	return ups, s.withPhotos(ctx, ups)
}

func (s *UpdateService) validatePhotos(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, ids []uuid.UUID) error {
	for _, id := range ids {
		d, err := repository.DocumentByID(ctx, tx, id)
		if err != nil || d.ProjectID != projectID || !d.IsImage() {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid photograph", map[string]any{"photo_ids": "must be images uploaded to this project"})
		}
	}
	return nil
}

func (s *UpdateService) currentProgress(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) (float64, error) {
	p, err := repository.ProjectByID(ctx, tx, projectID)
	if err != nil {
		return 0, err
	}
	return PublishedProgress(p.CalculatedProgress, p.ActiveAdjustment), nil
}

// publish marks the update published and makes its photographs client-visible when the update is client-facing.
func (s *UpdateService) publish(ctx context.Context, tx pgx.Tx, actor models.Actor, u *models.ProjectUpdate) error {
	now := s.now()
	prog, err := s.currentProgress(ctx, tx, u.ProjectID)
	if err != nil {
		return err
	}
	u.Status, u.PublishedAt, u.ProgressSnapshot = "PUBLISHED", &now, prog
	if u.ClientVisible {
		for _, id := range u.PhotoIDs {
			if _, err := tx.Exec(ctx, `UPDATE documents SET client_visible=true, published_at=COALESCE(published_at, now()), updated_at=now() WHERE id=$1 AND NOT client_visible`, id); err != nil {
				return err
			}
		}
	}
	if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "update.published", EntityType: "project_update", EntityID: &u.ID, ProjectID: &u.ProjectID,
		After: map[string]any{"title": u.Title, "client_visible": u.ClientVisible, "progress": prog}}); err != nil {
		return err
	}
	if u.ClientVisible {
		return enqueue(ctx, tx, EvtUpdatePublished, "project_update", &u.ID, &u.ProjectID, map[string]any{"title": u.Title})
	}
	return nil
}

func (s *UpdateService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, in UpdateInput) (*models.ProjectUpdate, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		u := &models.ProjectUpdate{ProjectID: projectID, Status: "DRAFT", AuthorID: actor.ID}
		if err := in.apply(u); err != nil {
			return err
		}
		prog, err := s.currentProgress(ctx, tx, projectID)
		if err != nil {
			return err
		}
		u.ProgressSnapshot = prog
		if err := repository.InsertUpdate(ctx, tx, u); err != nil {
			return err
		}
		id = u.ID
		if in.PhotoIDs != nil {
			if err := s.validatePhotos(ctx, tx, projectID, *in.PhotoIDs); err != nil {
				return err
			}
			if err := repository.SetUpdatePhotos(ctx, tx, u.ID, *in.PhotoIDs); err != nil {
				return err
			}
			u.PhotoIDs = *in.PhotoIDs
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "update.created", EntityType: "project_update", EntityID: &u.ID, ProjectID: &projectID,
			After: map[string]any{"title": u.Title, "period_start": u.PeriodStart, "period_end": u.PeriodEnd}}); err != nil {
			return err
		}
		if in.Publish {
			if err := s.publish(ctx, tx, actor, u); err != nil {
				return err
			}
			return repository.SaveUpdate(ctx, tx, u)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.get(ctx, id)
}

func (s *UpdateService) get(ctx context.Context, id uuid.UUID) (*models.ProjectUpdate, error) {
	u, err := repository.UpdateByID(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	list := []models.ProjectUpdate{*u}
	if err := s.withPhotos(ctx, list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

func (s *UpdateService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in UpdateInput) (*models.ProjectUpdate, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		u, err := repository.UpdateByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Update")
		}
		if _, err := requireManage(ctx, tx, actor, u.ProjectID); err != nil {
			return err
		}
		before := map[string]any{"title": u.Title, "client_visible": u.ClientVisible, "status": u.Status}
		wasClientVisible := u.ClientVisible
		if err := in.apply(u); err != nil {
			return err
		}
		if in.PhotoIDs != nil {
			if err := s.validatePhotos(ctx, tx, u.ProjectID, *in.PhotoIDs); err != nil {
				return err
			}
			if err := repository.SetUpdatePhotos(ctx, tx, u.ID, *in.PhotoIDs); err != nil {
				return err
			}
			u.PhotoIDs = *in.PhotoIDs
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "update.edited", EntityType: "project_update", EntityID: &u.ID, ProjectID: &u.ProjectID,
			Before: before, After: map[string]any{"title": u.Title, "client_visible": u.ClientVisible, "status": u.Status}}); err != nil {
			return err
		}
		if in.Publish && u.Status != "PUBLISHED" {
			if err := s.publish(ctx, tx, actor, u); err != nil {
				return err
			}
		} else if u.Status == "PUBLISHED" && u.ClientVisible && !wasClientVisible {
			if err := enqueue(ctx, tx, EvtUpdatePublished, "project_update", &u.ID, &u.ProjectID, map[string]any{"title": u.Title}); err != nil {
				return err
			}
		}
		return repository.SaveUpdate(ctx, tx, u)
	})
	if err != nil {
		return nil, err
	}
	return s.get(ctx, id)
}

func (s *UpdateService) Publish(ctx context.Context, actor models.Actor, id uuid.UUID) (*models.ProjectUpdate, error) {
	return s.Update(ctx, actor, id, UpdateInput{Publish: true})
}

// ---------------------------------------------------------------------------
// Expenses & budget (restricted to administrators and the project's manager)
// ---------------------------------------------------------------------------

type ExpenseService struct{ *Deps }

type BudgetSummary struct {
	Currency       string             `json:"currency"`
	ApprovedBudget float64            `json:"approved_budget"`
	BaselineBudget *float64           `json:"baseline_budget"`
	Spent          float64            `json:"spent"`
	Remaining      float64            `json:"remaining"`
	Utilization    float64            `json:"utilization_pct"`
	ByCategory     map[string]float64 `json:"by_category"`
}

func (s *ExpenseService) summary(ctx context.Context, q database.DBTX, p *models.Project) (*BudgetSummary, error) {
	t, err := repository.SumExpenses(ctx, q, p.ID, p.Currency)
	if err != nil {
		return nil, err
	}
	b := &BudgetSummary{Currency: p.Currency, ApprovedBudget: p.Budget, Spent: round2(t.Total), Remaining: round2(p.Budget - t.Total), ByCategory: t.ByCategory}
	if p.Budget > 0 {
		b.Utilization = round2(100 * t.Total / p.Budget)
	}
	if bl, err := repository.CurrentBaseline(ctx, q, p.ID); err == nil {
		v := bl.Budget
		b.BaselineBudget = &v
	}
	return b, nil
}

func (s *ExpenseService) requireFinance(ctx context.Context, actor models.Actor, projectID uuid.UUID) (*projectAccess, error) {
	pa, err := requireView(ctx, s.DB, actor, projectID)
	if err != nil {
		return nil, err
	}
	if !pa.CanManage {
		return nil, httpx.Forbidden("Financial information is restricted")
	}
	return pa, nil
}

func (s *ExpenseService) Budget(ctx context.Context, actor models.Actor, projectID uuid.UUID) (*BudgetSummary, []models.Expense, error) {
	if _, err := s.requireFinance(ctx, actor, projectID); err != nil {
		return nil, nil, err
	}
	p, err := repository.ProjectByID(ctx, s.DB, projectID)
	if err != nil {
		return nil, nil, err
	}
	sum, err := s.summary(ctx, s.DB, p)
	if err != nil {
		return nil, nil, err
	}
	ex, err := repository.ListExpenses(ctx, s.DB, projectID)
	return sum, ex, err
}

type ExpenseInput struct {
	Category        string      `json:"category"`
	Description     string      `json:"description"`
	Amount          float64     `json:"amount"`
	TransactionDate models.Date `json:"transaction_date"`
}

func (s *ExpenseService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, in ExpenseInput) (*models.Expense, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		p, err := repository.ProjectByID(ctx, tx, projectID)
		if err != nil {
			return err
		}
		v := httpx.NewValidator()
		v.OneOf("category", in.Category, models.ExpenseCategories...)
		in.Description = strings.TrimSpace(in.Description)
		v.Required("description", in.Description)
		v.MaxLen("description", in.Description, 1000)
		v.Check(in.Amount > 0 && in.Amount < 1e13, "amount", "must be a positive amount")
		v.Check(math.Abs(math.Round(in.Amount*100)-in.Amount*100) < 1e-6, "amount", "may have at most two decimal places")
		v.Check(!in.TransactionDate.IsZero(), "transaction_date", "is required")
		v.Check(!in.TransactionDate.After(s.today()), "transaction_date", "cannot be in the future")
		if err := v.Err(); err != nil {
			return err
		}
		e := &models.Expense{ProjectID: projectID, Category: in.Category, Description: in.Description, Amount: round2(in.Amount), Currency: p.Currency,
			TransactionDate: in.TransactionDate, RecordedBy: actor.ID}
		if err := repository.InsertExpense(ctx, tx, e); err != nil {
			return err
		}
		id = e.ID
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "expense.recorded", EntityType: "expense", EntityID: &e.ID, ProjectID: &projectID,
			After: map[string]any{"category": e.Category, "amount": e.Amount, "currency": e.Currency, "date": e.TransactionDate, "description": e.Description}})
	})
	if err != nil {
		return nil, err
	}
	return repository.ExpenseByID(ctx, s.DB, id)
}

func (s *ExpenseService) Void(ctx context.Context, actor models.Actor, id uuid.UUID, reason string) (*models.Expense, error) {
	reason = strings.TrimSpace(reason)
	err := s.tx(ctx, func(tx pgx.Tx) error {
		e, err := repository.ExpenseByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Expense")
		}
		if _, err := requireManage(ctx, tx, actor, e.ProjectID); err != nil {
			return err
		}
		if e.VoidedAt != nil {
			return httpx.Conflict("Expense already voided")
		}
		if len(reason) < 5 {
			return httpx.Unprocessable("VALIDATION_FAILED", "A reason is required", map[string]any{"reason": "must be at least 5 characters"})
		}
		if err := repository.VoidExpense(ctx, tx, id, actor.ID, reason); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "expense.voided", EntityType: "expense", EntityID: &id, ProjectID: &e.ProjectID,
			Before: map[string]any{"amount": e.Amount, "category": e.Category}, Metadata: map[string]any{"reason": reason}})
	})
	if err != nil {
		return nil, err
	}
	return repository.ExpenseByID(ctx, s.DB, id)
}
