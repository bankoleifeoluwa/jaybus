package service

import (
	"context"
	"errors"
	"fmt"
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

type ProgressService struct {
	*Deps
	settings *SettingsService
}

type PhaseProgress struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Weight   float64   `json:"weight"`
	Status   string    `json:"status"`
	Progress float64   `json:"progress"`
	Included bool      `json:"included"`
}

// ProgressView is the full, explainable progress picture of a project.
type ProgressView struct {
	CalculatedProgress  float64         `json:"calculated_progress"`
	Adjustment          float64         `json:"adjustment"`
	AdjustmentAt        *time.Time      `json:"adjustment_at"`
	PublishedProgress   float64         `json:"published_progress"`
	CalculatedAt        *time.Time      `json:"calculated_at"`
	PlannedProgress     float64         `json:"planned_progress"`
	PlannedBasis        string          `json:"planned_basis"` // BASELINE | CURRENT_PLAN
	ScheduleVariance    float64         `json:"schedule_variance"`
	BehindSchedule      bool            `json:"behind_schedule"`
	PlannedEndDate      models.Date     `json:"planned_end_date"`
	BaselineEndDate     *models.Date    `json:"baseline_end_date"`
	ForecastEndDate     models.Date     `json:"forecast_end_date"`
	ForecastSlipDays    int             `json:"forecast_slip_days"`
	Phases              []PhaseProgress `json:"phases"`
	ExcludedTasks       int             `json:"excluded_tasks"`
	Rules               string          `json:"rules"`
}

const progressRules = "Weighted by task weight within each phase and by phase weight across the project. Cancelled tasks and cancelled or zero-weight phases are excluded from the calculation. Completed tasks count as 100%. Phases without tasks count as 0% until tasks are added."

// behindThreshold: work completion this many points below planned → flagged behind schedule.
const behindThreshold = 5.0

func toPTasks(tasks []models.Task) []PTask {
	out := make([]PTask, 0, len(tasks))
	for _, t := range tasks {
		out = append(out, PTask{ID: t.ID, PhaseID: t.PhaseID, ParentID: t.ParentTaskID, Status: t.Status, Pct: t.CompletionPct, Weight: t.Weight, Start: t.StartDate, End: t.DueDate})
	}
	return out
}

func toPPhases(phases []models.Phase) []PPhase {
	out := make([]PPhase, 0, len(phases))
	for _, p := range phases {
		out = append(out, PPhase{ID: p.ID, Weight: p.Weight, Status: p.Status, Start: p.StartDate, End: p.EndDate})
	}
	return out
}

// Recalculate recomputes calculated progress inside tx and records an outbox event when it changes.
// Must be called in the same transaction as any change to tasks, phases or weights.
func (s *ProgressService) Recalculate(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, reason string) (float64, error) {
	if err := repository.LockProject(ctx, tx, projectID); err != nil {
		return 0, err
	}
	phases, err := repository.ListPhases(ctx, tx, projectID)
	if err != nil {
		return 0, err
	}
	tasks, err := repository.ListProjectTasks(ctx, tx, projectID)
	if err != nil {
		return 0, err
	}
	res := ComputeProgress(toPPhases(phases), toPTasks(tasks))
	prev, err := repository.SetCalculatedProgress(ctx, tx, projectID, res.Project)
	if err != nil {
		return 0, err
	}
	if math.Abs(prev-res.Project) >= 0.01 || reason == "adjustment" {
		adj, _, err := repository.ActiveAdjustment(ctx, tx, projectID)
		if err != nil {
			return 0, err
		}
		if err := enqueue(ctx, tx, EvtProgressRecalculated, "project", &projectID, &projectID, map[string]any{
			"previous_calculated": prev, "calculated": res.Project, "adjustment": adj,
			"published": PublishedProgress(res.Project, adj), "reason": reason,
		}); err != nil {
			return 0, err
		}
	}
	return res.Project, nil
}

// RecalculateAll rebuilds the cache for every project (maintenance command).
func (s *ProgressService) RecalculateAll(ctx context.Context) (int, error) {
	rows, err := s.DB.Query(ctx, `SELECT id FROM projects`)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.tx(ctx, func(tx pgx.Tx) error { _, err := s.Recalculate(ctx, tx, id, "maintenance"); return err }); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// View computes the full progress view. q may be a pool or tx. Access must be checked by the caller.
func (s *ProgressService) View(ctx context.Context, q database.DBTX, project *models.Project) (*ProgressView, error) {
	phases, err := repository.ListPhases(ctx, q, project.ID)
	if err != nil {
		return nil, err
	}
	tasks, err := repository.ListProjectTasks(ctx, q, project.ID)
	if err != nil {
		return nil, err
	}
	adj, adjAt, err := repository.ActiveAdjustment(ctx, q, project.ID)
	if err != nil {
		return nil, err
	}
	res := ComputeProgress(toPPhases(phases), toPTasks(tasks))
	today := s.today()
	v := &ProgressView{
		// Report the persisted cache so the number matches lists/dashboards; it is rebuilt transactionally on every change.
		CalculatedProgress: project.CalculatedProgress,
		Adjustment:         adj,
		AdjustmentAt:       adjAt,
		PublishedProgress:  PublishedProgress(project.CalculatedProgress, adj),
		CalculatedAt:       project.ProgressCalculatedAt,
		PlannedEndDate:     project.PlannedEndDate,
		ExcludedTasks:      res.ExcludedTasks,
		Rules:              progressRules,
		Phases:             []PhaseProgress{},
	}
	for _, ph := range phases {
		v.Phases = append(v.Phases, PhaseProgress{ID: ph.ID, Name: ph.Name, Weight: ph.Weight, Status: ph.Status, Progress: res.Phases[ph.ID],
			Included: ph.Status != "CANCELLED" && ph.Weight > 0})
	}

	// Planned progress: prefer the approved baseline.
	bl, err := repository.CurrentBaseline(ctx, q, project.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if bl != nil {
		items, err := repository.BaselineItems(ctx, q, bl.ID)
		if err != nil {
			return nil, err
		}
		cancelled := map[uuid.UUID]bool{}
		for _, t := range tasks {
			if t.Status == models.TaskCancelled {
				cancelled[t.ID] = true
			}
		}
		bPhases, bTasks := baselineToPlan(items, cancelled)
		v.PlannedProgress = ComputePlannedProgress(bPhases, bTasks, today)
		v.PlannedBasis = "BASELINE"
		end := bl.PlannedEndDate
		v.BaselineEndDate = &end
	} else {
		v.PlannedProgress = ComputePlannedProgress(toPPhases(phases), toPTasks(tasks), today)
		v.PlannedBasis = "CURRENT_PLAN"
	}
	v.ScheduleVariance = round2(v.PublishedProgress - v.PlannedProgress)
	v.ForecastEndDate = ForecastCompletion(tasks, today, project.PlannedEndDate)
	if project.ActualEndDate != nil {
		v.ForecastEndDate = *project.ActualEndDate
	}
	ref := project.PlannedEndDate
	if v.BaselineEndDate != nil {
		ref = *v.BaselineEndDate
	}
	v.ForecastSlipDays = ref.DaysUntil(v.ForecastEndDate)
	if v.ForecastSlipDays < 0 {
		v.ForecastSlipDays = 0
	}
	active := project.Status != "COMPLETED" && project.Status != "CANCELLED" && project.Status != "ARCHIVED"
	v.BehindSchedule = active && (v.ScheduleVariance <= -behindThreshold || v.ForecastSlipDays > 0)
	return v, nil
}

func baselineToPlan(items []models.BaselineItem, cancelled map[uuid.UUID]bool) ([]PPhase, []PTask) {
	phaseIDs := map[uuid.UUID]bool{}
	var phases []PPhase
	for _, it := range items {
		if it.ItemType == "PHASE" {
			phaseIDs[it.ItemID] = true
			w := 1.0
			if it.Weight != nil {
				w = *it.Weight
			}
			phases = append(phases, PPhase{ID: it.ItemID, Weight: w, Start: it.StartDate, End: it.EndDate})
		}
	}
	// First pass: top-level tasks (parent is a phase) so we can resolve subtask phases.
	taskPhase := map[uuid.UUID]uuid.UUID{}
	for _, it := range items {
		if it.ItemType == "TASK" && it.ParentID != nil && phaseIDs[*it.ParentID] {
			taskPhase[it.ItemID] = *it.ParentID
		}
	}
	var tasks []PTask
	for _, it := range items {
		if it.ItemType != "TASK" || it.StartDate == nil || it.EndDate == nil || it.ParentID == nil {
			continue
		}
		w := 1.0
		if it.Weight != nil {
			w = *it.Weight
		}
		status := ""
		if cancelled[it.ItemID] {
			status = models.TaskCancelled
		}
		t := PTask{ID: it.ItemID, Weight: w, Start: *it.StartDate, End: *it.EndDate, Status: status}
		if phaseIDs[*it.ParentID] {
			t.PhaseID = *it.ParentID
		} else if ph, ok := taskPhase[*it.ParentID]; ok {
			parent := *it.ParentID
			t.PhaseID, t.ParentID = ph, &parent
		} else {
			continue
		}
		tasks = append(tasks, t)
	}
	return phases, tasks
}

// Get returns the progress view after checking access.
func (s *ProgressService) Get(ctx context.Context, actor models.Actor, projectID uuid.UUID) (*ProgressView, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	p, err := repository.ProjectByID(ctx, s.DB, projectID)
	if err != nil {
		return nil, err
	}
	return s.View(ctx, s.DB, p)
}

type AdjustmentInput struct {
	Adjustment *float64 `json:"adjustment"`
	Reason     string   `json:"reason"`
}

// CreateAdjustment records a manager adjustment. It never touches calculated progress or task values.
func (s *ProgressService) CreateAdjustment(ctx context.Context, actor models.Actor, projectID uuid.UUID, in AdjustmentInput) (*models.ProgressAdjustment, error) {
	var out *models.ProgressAdjustment
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		st, err := s.settings.Load(ctx, tx)
		if err != nil {
			return err
		}
		if err := repository.LockProject(ctx, tx, projectID); err != nil {
			return err
		}
		p, err := repository.ProjectByID(ctx, tx, projectID)
		if err != nil {
			return err
		}
		v := httpx.NewValidator()
		v.Check(in.Adjustment != nil, "adjustment", "is required")
		reason := strings.TrimSpace(in.Reason)
		v.Check(len(reason) >= 10, "reason", "must explain the adjustment (at least 10 characters)")
		v.MaxLen("reason", reason, 2000)
		if in.Adjustment != nil {
			a := *in.Adjustment
			v.Check(math.Abs(a) <= st.MaxProgressAdjustment, "adjustment", fmt.Sprintf("must be between -%.0f and +%.0f percentage points", st.MaxProgressAdjustment, st.MaxProgressAdjustment))
			v.Check(math.Round(a*100) == a*100, "adjustment", "may have at most two decimal places")
			res := p.CalculatedProgress + a
			v.Check(res >= 0 && res <= 100, "adjustment", fmt.Sprintf("would put published progress outside 0–100%% (calculated is %.2f%%)", p.CalculatedProgress))
		}
		if err := v.Err(); err != nil {
			return err
		}
		a := &models.ProgressAdjustment{ProjectID: projectID, CalculatedProgress: p.CalculatedProgress, Adjustment: *in.Adjustment,
			ResultingProgress: PublishedProgress(p.CalculatedProgress, *in.Adjustment), Reason: reason, CreatedBy: actor.ID, CreatedByName: actor.Name}
		if err := repository.InsertAdjustment(ctx, tx, a); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "progress.adjusted", EntityType: "progress_adjustment", EntityID: &a.ID, ProjectID: &projectID,
			Before: map[string]any{"adjustment": p.ActiveAdjustment, "published": PublishedProgress(p.CalculatedProgress, p.ActiveAdjustment)},
			After:  map[string]any{"adjustment": a.Adjustment, "published": a.ResultingProgress, "calculated": a.CalculatedProgress, "reason": reason}}); err != nil {
			return err
		}
		out = a
		_, err = s.Recalculate(ctx, tx, projectID, "adjustment")
		return err
	})
	return out, err
}

func (s *ProgressService) ReverseAdjustment(ctx context.Context, actor models.Actor, id uuid.UUID, reason string) (*models.ProgressAdjustment, error) {
	var out *models.ProgressAdjustment
	err := s.tx(ctx, func(tx pgx.Tx) error {
		a, err := repository.AdjustmentByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Adjustment")
		}
		if _, err := requireManage(ctx, tx, actor, a.ProjectID); err != nil {
			return err
		}
		if a.ReversedAt != nil {
			return httpx.Conflict("Adjustment has already been reversed")
		}
		reason = strings.TrimSpace(reason)
		if len(reason) < 10 {
			return httpx.Unprocessable("VALIDATION_FAILED", "A reason is required", map[string]any{"reason": "must be at least 10 characters"})
		}
		if err := repository.ReverseAdjustment(ctx, tx, id, actor.ID, reason); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "progress.adjustment_reversed", EntityType: "progress_adjustment", EntityID: &a.ID,
			ProjectID: &a.ProjectID, Before: map[string]any{"adjustment": a.Adjustment}, Metadata: map[string]any{"reason": reason}}); err != nil {
			return err
		}
		if _, err := s.Recalculate(ctx, tx, a.ProjectID, "adjustment"); err != nil {
			return err
		}
		out, err = repository.AdjustmentByID(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *ProgressService) ListAdjustments(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.ProgressAdjustment, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	return repository.ListAdjustments(ctx, s.DB, projectID)
}
