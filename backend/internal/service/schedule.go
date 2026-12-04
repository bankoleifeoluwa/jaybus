package service

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

type ScheduleService struct{ *Deps }

type DateChange struct {
	TaskID    uuid.UUID   `json:"task_id"`
	StartDate models.Date `json:"start_date"`
	DueDate   models.Date `json:"due_date"`
}

type ScheduleChangeInput struct {
	Changes []DateChange `json:"changes"`
	Cascade bool         `json:"cascade"`
}

type AppliedChange struct {
	TaskID      uuid.UUID   `json:"task_id"`
	Title       string      `json:"title"`
	FromStart   models.Date `json:"from_start"`
	FromDue     models.Date `json:"from_due"`
	StartDate   models.Date `json:"start_date"`
	DueDate     models.Date `json:"due_date"`
	Cascaded    bool        `json:"cascaded"`
}

// ScheduleView is everything the Gantt chart needs. The backend is authoritative.
type ScheduleView struct {
	ProjectID      uuid.UUID           `json:"project_id"`
	StartDate      models.Date         `json:"start_date"`
	PlannedEndDate models.Date         `json:"planned_end_date"`
	ForecastEnd    models.Date         `json:"forecast_end_date"`
	Today          models.Date         `json:"today"`
	Phases         []models.Phase      `json:"phases"`
	Tasks          []models.Task       `json:"tasks"`
	Milestones     []models.Milestone  `json:"milestones"`
	Dependencies   []models.Dependency `json:"dependencies"`
	Baseline       *models.Baseline    `json:"baseline"`
	CanEdit        bool                `json:"can_edit"`
}

func (s *ScheduleService) Get(ctx context.Context, actor models.Actor, projectID uuid.UUID) (*ScheduleView, error) {
	pa, err := requireView(ctx, s.DB, actor, projectID)
	if err != nil {
		return nil, err
	}
	v, err := s.build(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	v.CanEdit = pa.CanManage && !pa.Archived
	return v, nil
}

// build assembles the schedule; clientOnly filters to client-visible tasks/milestones.
func (s *ScheduleService) build(ctx context.Context, projectID uuid.UUID, clientOnly bool) (*ScheduleView, error) {
	p, err := repository.ProjectByID(ctx, s.DB, projectID)
	if err != nil {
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
	deps, err := repository.ListDependencies(ctx, s.DB, projectID)
	if err != nil {
		return nil, err
	}
	ms, err := repository.ListMilestones(ctx, s.DB, projectID, clientOnly)
	if err != nil {
		return nil, err
	}
	today := s.today()
	res := ComputeProgress(toPPhases(phases), toPTasks(tasks))
	for i := range phases {
		phases[i].Progress = res.Phases[phases[i].ID]
	}
	visible := map[uuid.UUID]bool{}
	outTasks := make([]models.Task, 0, len(tasks))
	for _, t := range tasks {
		if clientOnly && (!t.ClientVisible || t.Status == models.TaskCancelled) {
			continue
		}
		if clientOnly && t.ParentTaskID != nil && !visibleParent(tasks, *t.ParentTaskID) {
			continue
		}
		if eff, ok := res.Tasks[t.ID]; ok && t.ParentTaskID == nil {
			t.CompletionPct = int(eff + 0.5)
		}
		t.IsOverdue = t.Active() && t.DueDate.Before(today)
		visible[t.ID] = true
		outTasks = append(outTasks, t)
	}
	outDeps := make([]models.Dependency, 0, len(deps))
	for _, d := range deps {
		if visible[d.PredecessorID] && visible[d.SuccessorID] {
			outDeps = append(outDeps, d)
		}
	}
	v := &ScheduleView{ProjectID: projectID, StartDate: p.StartDate, PlannedEndDate: p.PlannedEndDate, Today: today,
		ForecastEnd: ForecastCompletion(tasks, today, p.PlannedEndDate), Phases: phases, Tasks: outTasks, Milestones: ms, Dependencies: outDeps}
	bl, err := repository.CurrentBaseline(ctx, s.DB, projectID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if bl != nil {
		if bl.Items, err = repository.BaselineItems(ctx, s.DB, bl.ID); err != nil {
			return nil, err
		}
		if clientOnly {
			items := bl.Items[:0]
			for _, it := range bl.Items {
				if it.ItemType == "PHASE" || visible[it.ItemID] {
					items = append(items, it)
				}
			}
			bl.Items = items
			bl.Reason, bl.ApprovedByName = "", ""
			bl.ApprovedBy = uuid.Nil
			bl.Budget = 0
		}
		v.Baseline = bl
	}
	return v, nil
}

func visibleParent(tasks []models.Task, parentID uuid.UUID) bool {
	for _, t := range tasks {
		if t.ID == parentID {
			return t.ClientVisible && t.Status != models.TaskCancelled
		}
	}
	return false
}

func (s *ScheduleService) Apply(ctx context.Context, actor models.Actor, projectID uuid.UUID, in ScheduleChangeInput) ([]AppliedChange, error) {
	if len(in.Changes) == 0 {
		return nil, httpx.Unprocessable("VALIDATION_FAILED", "No changes supplied", map[string]any{"changes": "must contain at least one change"})
	}
	if len(in.Changes) > 500 {
		return nil, httpx.Unprocessable("VALIDATION_FAILED", "Too many changes", nil)
	}
	var out []AppliedChange
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		var err error
		out, err = s.applyInTx(ctx, tx, actor, projectID, in.Changes, in.Cascade)
		return err
	})
	return out, err
}

// applyInTx validates and persists date changes (with optional cascade). Caller must hold manage rights.
func (s *ScheduleService) applyInTx(ctx context.Context, tx pgx.Tx, actor models.Actor, projectID uuid.UUID, changes []DateChange, cascade bool, focus ...uuid.UUID) ([]AppliedChange, error) {
	tasks, err := repository.ListProjectTasks(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	deps, err := repository.ListDependencies(ctx, tx, projectID)
	if err != nil {
		return nil, err
	}
	smap := map[uuid.UUID]*STask{}
	orig := map[uuid.UUID]models.Task{}
	for _, t := range tasks {
		smap[t.ID] = &STask{ID: t.ID, ParentID: t.ParentTaskID, Title: t.Title, Start: t.StartDate, End: t.DueDate, Status: t.Status}
		orig[t.ID] = t
	}
	sdeps := make([]SDep, 0, len(deps))
	for _, d := range deps {
		sdeps = append(sdeps, SDep{ID: d.ID, PredecessorID: d.PredecessorID, SuccessorID: d.SuccessorID, Type: d.Type, Lag: d.LagDays})
	}
	direct := map[uuid.UUID]bool{}
	for _, c := range changes {
		st := smap[c.TaskID]
		if st == nil {
			return nil, httpx.Unprocessable("VALIDATION_FAILED", "Task does not belong to this project", map[string]any{"task_id": c.TaskID.String()})
		}
		if c.StartDate.IsZero() || c.DueDate.IsZero() {
			return nil, httpx.Unprocessable("VALIDATION_FAILED", "Start and due dates are required", nil)
		}
		if c.DueDate.Before(c.StartDate) {
			return nil, httpx.Unprocessable("INVALID_SCHEDULE", "Due date must be on or after start date", map[string]any{"task_id": c.TaskID.String()})
		}
		if st.frozen() && (!st.Start.Equal(c.StartDate) || !st.End.Equal(c.DueDate)) {
			return nil, httpx.Unprocessable("INVALID_SCHEDULE", "Completed or cancelled tasks cannot be rescheduled", map[string]any{"task_id": c.TaskID.String()})
		}
		st.Start, st.End = c.StartDate, c.DueDate
		direct[c.TaskID] = true
	}
	if cascade {
		if _, err := Cascade(smap, sdeps); err != nil {
			return nil, httpx.Unprocessable("INVALID_SCHEDULE", err.Error(), nil)
		}
	}
	// Only conflicts that involve a task touched by this change block it; pre-existing issues elsewhere are not the caller's fault.
	touched := map[uuid.UUID]bool{}
	for _, id := range focus {
		touched[id] = true
	}
	for id, st := range smap {
		if direct[id] || !st.Start.Equal(orig[id].StartDate) || !st.End.Equal(orig[id].DueDate) {
			touched[id] = true
		}
	}
	var blocking []Violation
	for _, v := range Validate(smap, sdeps) {
		if touched[v.TaskID] || (v.RelatedTaskID != nil && touched[*v.RelatedTaskID]) {
			blocking = append(blocking, v)
		}
	}
	if len(blocking) > 0 {
		return nil, httpx.Unprocessable("SCHEDULE_CONFLICT", "The change violates scheduling constraints", map[string]any{"violations": blocking})
	}
	var applied []AppliedChange
	for id, st := range smap {
		o := orig[id]
		if st.Start.Equal(o.StartDate) && st.End.Equal(o.DueDate) {
			continue
		}
		if err := repository.UpdateTaskDates(ctx, tx, id, st.Start, st.End, actor.ID); err != nil {
			return nil, err
		}
		taskID := id
		ac := AppliedChange{TaskID: id, Title: o.Title, FromStart: o.StartDate, FromDue: o.DueDate, StartDate: st.Start, DueDate: st.End, Cascaded: !direct[id]}
		applied = append(applied, ac)
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "task.schedule_changed", EntityType: "task", EntityID: &taskID, ProjectID: &projectID,
			Before: map[string]any{"start_date": o.StartDate, "due_date": o.DueDate}, After: map[string]any{"start_date": st.Start, "due_date": st.End},
			Metadata: map[string]any{"cascaded": ac.Cascaded}}); err != nil {
			return nil, err
		}
	}
	if len(applied) > 0 {
		if err := enqueue(ctx, tx, EvtScheduleChanged, "project", &projectID, &projectID, map[string]any{"changes": len(applied)}); err != nil {
			return nil, err
		}
	}
	if applied == nil {
		applied = []AppliedChange{}
	}
	return applied, nil
}
