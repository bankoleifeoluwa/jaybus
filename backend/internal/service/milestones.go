package service

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

// ---------------------------------------------------------------------------
// Baselines
// ---------------------------------------------------------------------------

type BaselineService struct{ *Deps }

func (s *BaselineService) Current(ctx context.Context, actor models.Actor, projectID uuid.UUID) (*models.Baseline, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	b, err := repository.CurrentBaseline(ctx, s.DB, projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	b.Items, err = repository.BaselineItems(ctx, s.DB, b.ID)
	return b, err
}

func (s *BaselineService) History(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.Baseline, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	return repository.ListBaselines(ctx, s.DB, projectID)
}

// Create captures the current plan as a new baseline. Previous baselines are kept (never overwritten).
func (s *BaselineService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, reason string) (*models.Baseline, error) {
	reason = strings.TrimSpace(reason)
	var out *models.Baseline
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		if err := repository.LockProject(ctx, tx, projectID); err != nil {
			return err
		}
		existing, err := repository.CurrentBaseline(ctx, tx, projectID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if existing != nil && len(reason) < 10 {
			return httpx.Unprocessable("VALIDATION_FAILED", "Re-baselining requires a justification", map[string]any{"reason": "must be at least 10 characters"})
		}
		p, err := repository.ProjectByID(ctx, tx, projectID)
		if err != nil {
			return err
		}
		phases, err := repository.ListPhases(ctx, tx, projectID)
		if err != nil {
			return err
		}
		tasks, err := repository.ListProjectTasks(ctx, tx, projectID)
		if err != nil {
			return err
		}
		ms, err := repository.ListMilestones(ctx, tx, projectID, false)
		if err != nil {
			return err
		}
		if len(tasks) == 0 {
			return httpx.Unprocessable("BASELINE_EMPTY", "Add phases and tasks before approving a baseline", nil)
		}
		if reason == "" {
			reason = "Initial approved baseline"
		}
		b := &models.Baseline{ProjectID: projectID, StartDate: p.StartDate, PlannedEndDate: p.PlannedEndDate, Budget: p.Budget, Currency: p.Currency,
			Reason: reason, ApprovedBy: actor.ID, ApprovedByName: actor.Name}
		if err := repository.InsertBaseline(ctx, tx, b); err != nil {
			return err
		}
		for _, ph := range phases {
			w := ph.Weight
			if err := repository.InsertBaselineItem(ctx, tx, models.BaselineItem{BaselineID: b.ID, ItemType: "PHASE", ItemID: ph.ID, Name: ph.Name,
				StartDate: ph.StartDate, EndDate: ph.EndDate, Weight: &w}); err != nil {
				return err
			}
		}
		for _, t := range tasks {
			parent := t.PhaseID
			if t.ParentTaskID != nil {
				parent = *t.ParentTaskID
			}
			start, end, w := t.StartDate, t.DueDate, t.Weight
			if err := repository.InsertBaselineItem(ctx, tx, models.BaselineItem{BaselineID: b.ID, ItemType: "TASK", ItemID: t.ID, ParentID: &parent, Name: t.Title,
				StartDate: &start, EndDate: &end, Weight: &w}); err != nil {
				return err
			}
		}
		for _, m := range ms {
			d := m.TargetDate
			if err := repository.InsertBaselineItem(ctx, tx, models.BaselineItem{BaselineID: b.ID, ItemType: "MILESTONE", ItemID: m.ID, ParentID: m.PhaseID, Name: m.Title,
				StartDate: &d, EndDate: &d}); err != nil {
				return err
			}
		}
		action := "baseline.created"
		var before any
		if existing != nil {
			action = "baseline.rebaselined"
			before = map[string]any{"version": existing.Version, "planned_end_date": existing.PlannedEndDate, "budget": existing.Budget}
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "baseline", EntityID: &b.ID, ProjectID: &projectID, Before: before,
			After: map[string]any{"version": b.Version, "start_date": b.StartDate, "planned_end_date": b.PlannedEndDate, "budget": b.Budget, "tasks": len(tasks), "reason": reason}}); err != nil {
			return err
		}
		out = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	out.Items, err = repository.BaselineItems(ctx, s.DB, out.ID)
	return out, err
}

// ---------------------------------------------------------------------------
// Milestones. Completion and client approval are separate events:
//   complete (requires_approval=false) → COMPLETED
//   complete (requires_approval=true)  → AWAITING_APPROVAL + pending approval → client decides → APPROVED | REJECTED
// ---------------------------------------------------------------------------

type MilestoneService struct{ *Deps }

type MilestoneInput struct {
	PhaseID              *uuid.UUID   `json:"phase_id"`
	ClearPhase           bool         `json:"clear_phase"`
	Title                *string      `json:"title"`
	Description          *string      `json:"description"`
	TargetDate           *models.Date `json:"target_date"`
	ActualCompletionDate *models.Date `json:"actual_completion_date"`
	Status               *string      `json:"status"`
	ResponsibleID        *uuid.UUID   `json:"responsible_id"`
	ClearResponsible     bool         `json:"clear_responsible"`
	CompletionNotes      *string      `json:"completion_notes"`
	ClientVisible        *bool        `json:"client_visible"`
	RequiresApproval     *bool        `json:"requires_approval"`
}

func (in MilestoneInput) onlyProgressFields() bool {
	return in.PhaseID == nil && !in.ClearPhase && in.Title == nil && in.Description == nil && in.TargetDate == nil &&
		in.ResponsibleID == nil && !in.ClearResponsible && in.ClientVisible == nil && in.RequiresApproval == nil
}

func (s *MilestoneService) List(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.Milestone, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	return repository.ListMilestones(ctx, s.DB, projectID, false)
}

func (s *MilestoneService) Approvals(ctx context.Context, actor models.Actor, milestoneID uuid.UUID) ([]models.Approval, error) {
	m, err := repository.MilestoneByID(ctx, s.DB, milestoneID)
	if err != nil {
		return nil, httpx.NotFound("Milestone")
	}
	if _, err := requireView(ctx, s.DB, actor, m.ProjectID); err != nil {
		return nil, httpx.NotFound("Milestone")
	}
	return repository.ListApprovals(ctx, s.DB, milestoneID)
}

func (s *MilestoneService) applyBasic(ctx context.Context, tx pgx.Tx, m *models.Milestone, in MilestoneInput) error {
	if in.ClearPhase {
		m.PhaseID = nil
	} else if in.PhaseID != nil {
		ph, err := repository.PhaseByID(ctx, tx, *in.PhaseID)
		if err != nil || ph.ProjectID != m.ProjectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid phase", map[string]any{"phase_id": "must belong to this project"})
		}
		id := *in.PhaseID
		m.PhaseID = &id
	}
	if in.Title != nil {
		m.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		m.Description = *in.Description
	}
	if in.TargetDate != nil {
		m.TargetDate = *in.TargetDate
	}
	if in.ClearResponsible {
		m.ResponsibleID = nil
	} else if in.ResponsibleID != nil {
		u, err := repository.UserByID(ctx, tx, *in.ResponsibleID)
		if err != nil || !u.IsActive {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid responsible person", map[string]any{"responsible_id": "must be an active employee"})
		}
		id := *in.ResponsibleID
		m.ResponsibleID = &id
	}
	if in.CompletionNotes != nil {
		m.CompletionNotes = *in.CompletionNotes
	}
	if in.ClientVisible != nil {
		m.ClientVisible = *in.ClientVisible
	}
	if in.RequiresApproval != nil {
		m.RequiresApproval = *in.RequiresApproval
	}
	v := httpx.NewValidator()
	v.Required("title", m.Title)
	v.MaxLen("title", m.Title, 300)
	v.Check(!m.TargetDate.IsZero(), "target_date", "is required")
	return v.Err()
}

func (s *MilestoneService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, in MilestoneInput) (*models.Milestone, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		m := &models.Milestone{ProjectID: projectID, Status: models.MilestonePending, ClientVisible: true, CreatedBy: &actor.ID}
		if err := s.applyBasic(ctx, tx, m, in); err != nil {
			return err
		}
		if in.Status != nil && *in.Status != models.MilestonePending && *in.Status != models.MilestoneInProgress {
			return httpx.Unprocessable("VALIDATION_FAILED", "New milestones start as PENDING or IN_PROGRESS", map[string]any{"status": "is invalid"})
		}
		if in.Status != nil {
			m.Status = *in.Status
		}
		if err := repository.InsertMilestone(ctx, tx, m); err != nil {
			return err
		}
		id = m.ID
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "milestone.created", EntityType: "milestone", EntityID: &m.ID, ProjectID: &projectID, After: m})
	})
	if err != nil {
		return nil, err
	}
	return repository.MilestoneByID(ctx, s.DB, id)
}

func (s *MilestoneService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in MilestoneInput) (*models.Milestone, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		m, err := repository.MilestoneByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Milestone")
		}
		pa, err := requireView(ctx, tx, actor, m.ProjectID)
		if err != nil {
			return httpx.NotFound("Milestone")
		}
		if pa.Archived {
			return httpx.Conflict("Project is archived")
		}
		isResponsible := m.ResponsibleID != nil && *m.ResponsibleID == actor.ID
		if !pa.CanManage && !(isResponsible && in.onlyProgressFields()) {
			return httpx.Forbidden("Only the project manager can change this milestone")
		}
		before := *m
		if m.Status == models.MilestoneAwaitingApproval && in.RequiresApproval != nil && !*in.RequiresApproval {
			return httpx.Conflict("Approval is pending; withdraw it by moving the milestone back to IN_PROGRESS first")
		}
		if err := s.applyBasic(ctx, tx, m, in); err != nil {
			return err
		}
		var events []string
		if in.Status != nil && *in.Status != before.Status {
			next := *in.Status
			switch next {
			case models.MilestoneCompleted:
				if before.Status == models.MilestoneApproved {
					return httpx.Conflict("Milestone is already approved")
				}
				d := s.today()
				if in.ActualCompletionDate != nil {
					d = *in.ActualCompletionDate
				}
				m.ActualCompletionDate = &d
				if m.RequiresApproval {
					m.Status = models.MilestoneAwaitingApproval
					if err := repository.InsertApproval(ctx, tx, m.ProjectID, m.ID, actor.ID); err != nil {
						return err
					}
					events = append(events, EvtMilestoneCompleted, EvtMilestoneAwaitingApproval)
				} else {
					m.Status = models.MilestoneCompleted
					events = append(events, EvtMilestoneCompleted)
				}
			case models.MilestonePending, models.MilestoneInProgress:
				m.Status, m.ActualCompletionDate = next, nil
				if err := repository.SupersedePendingApprovals(ctx, tx, m.ID); err != nil {
					return err
				}
			case models.MilestoneApproved, models.MilestoneRejected, models.MilestoneAwaitingApproval, models.MilestoneOverdue:
				return httpx.Unprocessable("VALIDATION_FAILED", "This status is set by the system or by the client", map[string]any{"status": "cannot be set directly"})
			default:
				return httpx.Unprocessable("VALIDATION_FAILED", "Invalid status", map[string]any{"status": "is invalid"})
			}
		} else if in.ActualCompletionDate != nil && m.ActualCompletionDate != nil {
			d := *in.ActualCompletionDate
			m.ActualCompletionDate = &d
		}
		// A target date moved into the future clears an OVERDUE flag.
		if m.Status == models.MilestoneOverdue && !m.TargetDate.Before(s.today()) {
			m.Status = models.MilestonePending
		}
		if err := repository.UpdateMilestone(ctx, tx, m); err != nil {
			return err
		}
		action := "milestone.updated"
		if len(events) > 0 {
			action = "milestone.completed"
		} else if !before.TargetDate.Equal(m.TargetDate) {
			action = "milestone.deadline_changed"
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "milestone", EntityID: &m.ID, ProjectID: &m.ProjectID,
			Before: map[string]any{"status": before.Status, "target_date": before.TargetDate, "title": before.Title, "client_visible": before.ClientVisible},
			After:  map[string]any{"status": m.Status, "target_date": m.TargetDate, "title": m.Title, "client_visible": m.ClientVisible, "actual_completion_date": m.ActualCompletionDate}}); err != nil {
			return err
		}
		for _, e := range events {
			if err := enqueue(ctx, tx, e, "milestone", &m.ID, &m.ProjectID, map[string]any{"title": m.Title, "client_visible": m.ClientVisible}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return repository.MilestoneByID(ctx, s.DB, id)
}

// MarkOverdue flips past-due milestones to OVERDUE (system action) and emits notifications.
func (s *MilestoneService) MarkOverdue(ctx context.Context) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		ms, err := repository.MarkOverdueMilestones(ctx, tx, s.today())
		if err != nil {
			return err
		}
		for _, m := range ms {
			id, pid := m.ID, m.ProjectID
			if err := writeAudit(ctx, tx, auditEntry{ActorName: "System", Action: "milestone.overdue", EntityType: "milestone", EntityID: &id, ProjectID: &pid,
				After: map[string]any{"status": models.MilestoneOverdue, "target_date": m.TargetDate}}); err != nil {
				return err
			}
			if err := enqueue(ctx, tx, EvtMilestoneOverdue, "milestone", &id, &pid, map[string]any{"title": m.Title}); err != nil {
				return err
			}
		}
		return nil
	})
}
