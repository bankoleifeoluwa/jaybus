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

type PhaseService struct {
	*Deps
	progress *ProgressService
	tasks    *TaskService
}

type PhaseInput struct {
	Name        *string      `json:"name"`
	Description *string      `json:"description"`
	Sequence    *int         `json:"sequence"`
	StartDate   *models.Date `json:"start_date"`
	EndDate     *models.Date `json:"end_date"`
	ClearDates  bool         `json:"clear_dates"`
	Weight      *float64     `json:"weight"`
	Status      *string      `json:"status"`
	// FirstTask is required when creating a phase: every phase must have at least one task.
	FirstTask *TaskInput `json:"first_task"`
}

// PhaseCreated is the response to creating a phase: the phase itself plus the task it was created with.
type PhaseCreated struct {
	*models.Phase
	FirstTask *models.Task `json:"first_task"`
}

// prefixDetails prefixes the field names of a validation error so the client can tell which part of the request
// they refer to (for example "first_task.title").
func prefixDetails(err error, prefix string) error {
	var he *httpx.Error
	if errors.As(err, &he) && he.Details != nil {
		d := make(map[string]any, len(he.Details))
		for k, v := range he.Details {
			d[prefix+k] = v
		}
		return &httpx.Error{Status: he.Status, Code: he.Code, Message: he.Message, Details: d}
	}
	return err
}

func (in PhaseInput) apply(p *models.Phase) error {
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		p.Description = *in.Description
	}
	if in.Sequence != nil {
		p.Sequence = *in.Sequence
	}
	if in.ClearDates {
		p.StartDate, p.EndDate = nil, nil
	}
	if in.StartDate != nil {
		d := *in.StartDate
		p.StartDate = &d
	}
	if in.EndDate != nil {
		d := *in.EndDate
		p.EndDate = &d
	}
	if in.Weight != nil {
		p.Weight = *in.Weight
	}
	if in.Status != nil {
		p.Status = *in.Status
	}
	v := httpx.NewValidator()
	v.Required("name", p.Name)
	v.MaxLen("name", p.Name, 200)
	v.Check(p.Weight >= 0 && p.Weight <= 10000, "weight", "must be between 0 and 10000")
	v.OneOf("status", p.Status, models.PhaseStatuses...)
	if p.StartDate != nil && p.EndDate != nil {
		v.Check(!p.EndDate.Before(*p.StartDate), "end_date", "must be on or after the start date")
	}
	return v.Err()
}

func (s *PhaseService) List(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.Phase, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	phases, err := repository.ListPhases(ctx, s.DB, projectID)
	if err != nil {
		return nil, err
	}
	tasks, err := repository.ListProjectTasks(ctx, s.DB, projectID)
	if err != nil {
		return nil, err
	}
	res := ComputeProgress(toPPhases(phases), toPTasks(tasks))
	for i := range phases {
		phases[i].Progress = res.Phases[phases[i].ID]
	}
	return phases, nil
}

// Create adds a phase together with its first task in one transaction: a phase without any task is never created.
func (s *PhaseService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, in PhaseInput) (*PhaseCreated, error) {
	p := &models.Phase{ProjectID: projectID, Weight: 1, Status: "NOT_STARTED"}
	var first *models.Task
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		if in.FirstTask == nil { // checked after access so people without access to the project only ever see "not found"
			return httpx.Unprocessable("VALIDATION_FAILED", "A phase needs at least one task",
				map[string]any{"first_task": "is required: every phase must have at least one task"})
		}
		if in.Sequence == nil {
			n, err := repository.MaxPhaseSequence(ctx, tx, projectID)
			if err != nil {
				return err
			}
			p.Sequence = n + 1
		}
		if err := in.apply(p); err != nil {
			return err
		}
		if err := repository.InsertPhase(ctx, tx, p); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "phase.created", EntityType: "phase", EntityID: &p.ID, ProjectID: &projectID, After: p}); err != nil {
			return err
		}
		ft := *in.FirstTask
		ft.PhaseID, ft.ParentTaskID, ft.ClearParent = &p.ID, nil, false
		t, err := s.tasks.createInTx(ctx, tx, actor, projectID, ft) // also recalculates project progress
		if err != nil {
			return prefixDetails(err, "first_task.")
		}
		first, err = repository.TaskByID(ctx, tx, t.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return &PhaseCreated{Phase: p, FirstTask: first}, nil
}

func (s *PhaseService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in PhaseInput) (*models.Phase, error) {
	var out *models.Phase
	err := s.tx(ctx, func(tx pgx.Tx) error {
		p, err := repository.PhaseByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Phase")
		}
		if _, err := requireManage(ctx, tx, actor, p.ProjectID); err != nil {
			return err
		}
		before := *p
		if err := in.apply(p); err != nil {
			return err
		}
		if err := repository.UpdatePhase(ctx, tx, p); err != nil {
			return err
		}
		action := "phase.updated"
		if before.Weight != p.Weight {
			action = "phase.weight_changed"
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "phase", EntityID: &p.ID, ProjectID: &p.ProjectID, Before: before, After: p}); err != nil {
			return err
		}
		out = p
		_, err = s.progress.Recalculate(ctx, tx, p.ProjectID, "phase_updated")
		return err
	})
	return out, err
}

// Delete removes an empty phase. Phases with tasks must be emptied first so no task history is lost.
func (s *PhaseService) Delete(ctx context.Context, actor models.Actor, id uuid.UUID) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		p, err := repository.PhaseByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Phase")
		}
		if _, err := requireManage(ctx, tx, actor, p.ProjectID); err != nil {
			return err
		}
		n, err := repository.CountPhaseTasks(ctx, tx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return httpx.Conflict("This phase contains tasks. Move them to another phase or cancel the phase instead.")
		}
		if err := repository.DeletePhase(ctx, tx, id); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "phase.deleted", EntityType: "phase", EntityID: &id, ProjectID: &p.ProjectID, Before: p}); err != nil {
			return err
		}
		_, err = s.progress.Recalculate(ctx, tx, p.ProjectID, "phase_removed")
		return err
	})
}
