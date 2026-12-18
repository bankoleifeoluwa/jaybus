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

type TaskService struct {
	*Deps
	progress *ProgressService
	schedule *ScheduleService
}

type TaskInput struct {
	PhaseID              *uuid.UUID   `json:"phase_id"`
	ParentTaskID         *uuid.UUID   `json:"parent_task_id"`
	ClearParent          bool         `json:"clear_parent"`
	Title                *string      `json:"title"`
	Description          *string      `json:"description"`
	AssigneeID           *uuid.UUID   `json:"assignee_id"`
	ClearAssignee        bool         `json:"clear_assignee"`
	Priority             *string      `json:"priority"`
	Status               *string      `json:"status"`
	StartDate            *models.Date `json:"start_date"`
	DueDate              *models.Date `json:"due_date"`
	EstimatedHours       *float64     `json:"estimated_hours"`
	ActualCompletionDate *models.Date `json:"actual_completion_date"`
	CompletionPct        *int         `json:"completion_pct"`
	Weight               *float64     `json:"weight"`
	SortOrder            *int         `json:"sort_order"`
	ClientVisible        *bool        `json:"client_visible"`
	Cascade              bool         `json:"cascade"`
}

// staffFieldsOnly reports whether the input touches only fields an assignee may change.
func (in TaskInput) staffFieldsOnly() bool {
	return in.PhaseID == nil && in.ParentTaskID == nil && !in.ClearParent && in.Title == nil && in.Description == nil &&
		in.AssigneeID == nil && !in.ClearAssignee && in.Priority == nil && in.StartDate == nil && in.DueDate == nil &&
		in.EstimatedHours == nil && in.Weight == nil && in.SortOrder == nil && in.ClientVisible == nil
}

type TaskDetail struct {
	models.Task
	Subtasks     []models.Task       `json:"subtasks"`
	Predecessors []models.Dependency `json:"predecessors"`
	Successors   []models.Dependency `json:"successors"`
	CanManage    bool                `json:"can_manage"`
	CanUpdate    bool                `json:"can_update"`
}

func (s *TaskService) List(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.Task, []models.Dependency, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, nil, err
	}
	tasks, err := repository.ListProjectTasks(ctx, s.DB, projectID)
	if err != nil {
		return nil, nil, err
	}
	today := s.today()
	for i := range tasks {
		tasks[i].IsOverdue = tasks[i].Active() && tasks[i].DueDate.Before(today)
	}
	deps, err := repository.ListDependencies(ctx, s.DB, projectID)
	return tasks, deps, err
}

// Mine returns open tasks assigned to the actor across non-archived projects.
func (s *TaskService) Mine(ctx context.Context, actor models.Actor, includeDone bool) ([]models.Task, error) {
	f := repository.TaskFilter{AssigneeID: &actor.ID, ExcludeArchived: true}
	if !includeDone {
		f.Statuses = []string{models.TaskBacklog, models.TaskTodo, models.TaskInProgress, models.TaskBlocked, models.TaskInReview}
	}
	tasks, err := repository.ListTasks(ctx, s.DB, f)
	if err != nil {
		return nil, err
	}
	today := s.today()
	for i := range tasks {
		tasks[i].IsOverdue = tasks[i].Active() && tasks[i].DueDate.Before(today)
	}
	return tasks, nil
}

func (s *TaskService) Get(ctx context.Context, actor models.Actor, id uuid.UUID) (*TaskDetail, error) {
	t, err := repository.TaskByID(ctx, s.DB, id)
	if err != nil {
		return nil, httpx.NotFound("Task")
	}
	pa, err := requireView(ctx, s.DB, actor, t.ProjectID)
	if err != nil {
		return nil, httpx.NotFound("Task")
	}
	all, err := repository.ListProjectTasks(ctx, s.DB, t.ProjectID)
	if err != nil {
		return nil, err
	}
	deps, err := repository.ListDependencies(ctx, s.DB, t.ProjectID)
	if err != nil {
		return nil, err
	}
	today := s.today()
	t.IsOverdue = t.Active() && t.DueDate.Before(today)
	d := &TaskDetail{Task: *t, Subtasks: []models.Task{}, Predecessors: []models.Dependency{}, Successors: []models.Dependency{}}
	for _, st := range all {
		if st.ParentTaskID != nil && *st.ParentTaskID == id {
			st.IsOverdue = st.Active() && st.DueDate.Before(today)
			d.Subtasks = append(d.Subtasks, st)
		}
	}
	for _, dep := range deps {
		if dep.SuccessorID == id {
			d.Predecessors = append(d.Predecessors, dep)
		}
		if dep.PredecessorID == id {
			d.Successors = append(d.Successors, dep)
		}
	}
	d.CanManage = pa.CanManage && !pa.Archived
	d.CanUpdate = d.CanManage || (!pa.Archived && t.AssigneeID != nil && *t.AssigneeID == actor.ID)
	return d, nil
}

func (s *TaskService) validateAssignee(ctx context.Context, tx pgx.Tx, actor models.Actor, projectID, userID uuid.UUID) error {
	u, err := repository.UserByID(ctx, tx, userID)
	if err != nil || !u.IsActive {
		return httpx.Unprocessable("VALIDATION_FAILED", "Invalid assignee", map[string]any{"assignee_id": "must be an active employee"})
	}
	// Assigning work makes the employee a project member so they can see the project.
	member, err := repository.IsMember(ctx, tx, projectID, userID)
	if err != nil {
		return err
	}
	if !member {
		if err := repository.UpsertMember(ctx, tx, projectID, userID, "", actor.ID); err != nil {
			return err
		}
		uid := userID
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.member_added", EntityType: "project_member", EntityID: &uid, ProjectID: &projectID,
			After: map[string]any{"user_id": userID, "name": u.FullName, "reason": "task assignment"}})
	}
	return nil
}

func (s *TaskService) normaliseStatus(t *models.Task, prevStatus string) {
	today := s.today()
	if t.Status == models.TaskCompleted {
		t.CompletionPct = 100
		if t.ActualCompletionDate == nil {
			t.ActualCompletionDate = &today
		}
	} else {
		t.ActualCompletionDate = nil
		if t.CompletionPct > 0 && (t.Status == models.TaskTodo || t.Status == models.TaskBacklog) && prevStatus == t.Status {
			t.Status = models.TaskInProgress
		}
	}
}

func (s *TaskService) validateStructure(ctx context.Context, q database.DBTX, t *models.Task) error {
	ph, err := repository.PhaseByID(ctx, q, t.PhaseID)
	if err != nil || ph.ProjectID != t.ProjectID {
		return httpx.Unprocessable("VALIDATION_FAILED", "Invalid phase", map[string]any{"phase_id": "must belong to this project"})
	}
	if t.ParentTaskID != nil {
		parent, err := repository.TaskByID(ctx, q, *t.ParentTaskID)
		if err != nil || parent.ProjectID != t.ProjectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid parent task", map[string]any{"parent_task_id": "must belong to this project"})
		}
		if parent.ParentTaskID != nil {
			return httpx.Unprocessable("VALIDATION_FAILED", "Subtasks cannot have subtasks", map[string]any{"parent_task_id": "must be a top-level task"})
		}
		if parent.ID == t.ID {
			return httpx.Unprocessable("VALIDATION_FAILED", "A task cannot be its own parent", map[string]any{"parent_task_id": "is invalid"})
		}
		if t.ID != uuid.Nil {
			if n, err := repository.CountSubtasks(ctx, q, t.ID); err != nil {
				return err
			} else if n > 0 {
				return httpx.Unprocessable("VALIDATION_FAILED", "A task with subtasks cannot become a subtask", map[string]any{"parent_task_id": "is invalid"})
			}
		}
		t.PhaseID = parent.PhaseID // subtasks always live in their parent's phase
		if t.StartDate.Before(parent.StartDate) || t.DueDate.After(parent.DueDate) {
			return httpx.Unprocessable("VALIDATION_FAILED", "Subtask dates must fall within the parent task", map[string]any{
				"start_date": "must be within " + parent.StartDate.String() + " and " + parent.DueDate.String()})
		}
	}
	return nil
}

func (s *TaskService) Create(ctx context.Context, actor models.Actor, projectID uuid.UUID, in TaskInput) (*models.Task, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(tx pgx.Tx) error {
		t, err := s.createInTx(ctx, tx, actor, projectID, in)
		if err != nil {
			return err
		}
		id = t.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return repository.TaskByID(ctx, s.DB, id)
}

// createInTx validates and inserts a task, with its audit record, assignment event and progress recalculation,
// inside the caller's transaction (also used to create a phase's first task atomically with the phase).
func (s *TaskService) createInTx(ctx context.Context, tx pgx.Tx, actor models.Actor, projectID uuid.UUID, in TaskInput) (*models.Task, error) {
	t := &models.Task{ProjectID: projectID, Status: models.TaskTodo, Priority: "NORMAL", Weight: 1, ClientVisible: true, CreatedBy: &actor.ID}
	if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
		return nil, err
	}
	if err := s.apply(t, in); err != nil {
		return nil, err
	}
	if err := s.validateStructure(ctx, tx, t); err != nil {
		return nil, err
	}
	if t.AssigneeID != nil {
		if err := s.validateAssignee(ctx, tx, actor, projectID, *t.AssigneeID); err != nil {
			return nil, err
		}
	}
	s.normaliseStatus(t, t.Status)
	if err := repository.InsertTask(ctx, tx, t); err != nil {
		return nil, err
	}
	if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "task.created", EntityType: "task", EntityID: &t.ID, ProjectID: &projectID, After: taskAuditView(t)}); err != nil {
		return nil, err
	}
	if t.AssigneeID != nil && *t.AssigneeID != actor.ID {
		if err := enqueue(ctx, tx, EvtTaskAssigned, "task", &t.ID, &projectID, map[string]any{"assignee_id": t.AssigneeID, "title": t.Title}); err != nil {
			return nil, err
		}
	}
	if _, err := s.progress.Recalculate(ctx, tx, projectID, "task_created"); err != nil {
		return nil, err
	}
	return t, nil
}

func (s *TaskService) apply(t *models.Task, in TaskInput) error {
	if in.PhaseID != nil {
		t.PhaseID = *in.PhaseID
	}
	if in.ClearParent {
		t.ParentTaskID = nil
	} else if in.ParentTaskID != nil {
		id := *in.ParentTaskID
		t.ParentTaskID = &id
	}
	if in.Title != nil {
		t.Title = strings.TrimSpace(*in.Title)
	}
	if in.Description != nil {
		t.Description = *in.Description
	}
	if in.ClearAssignee {
		t.AssigneeID = nil
	} else if in.AssigneeID != nil {
		id := *in.AssigneeID
		t.AssigneeID = &id
	}
	if in.Priority != nil {
		t.Priority = *in.Priority
	}
	if in.Status != nil {
		t.Status = *in.Status
	}
	if in.StartDate != nil {
		t.StartDate = *in.StartDate
	}
	if in.DueDate != nil {
		t.DueDate = *in.DueDate
	}
	if in.EstimatedHours != nil {
		h := *in.EstimatedHours
		t.EstimatedHours = &h
	}
	if in.ActualCompletionDate != nil {
		d := *in.ActualCompletionDate
		t.ActualCompletionDate = &d
	}
	if in.CompletionPct != nil {
		t.CompletionPct = *in.CompletionPct
	}
	if in.Weight != nil {
		t.Weight = *in.Weight
	}
	if in.SortOrder != nil {
		t.SortOrder = *in.SortOrder
	}
	if in.ClientVisible != nil {
		t.ClientVisible = *in.ClientVisible
	}
	v := httpx.NewValidator()
	v.Required("title", t.Title)
	v.MaxLen("title", t.Title, 300)
	v.Check(t.PhaseID != uuid.Nil || t.ParentTaskID != nil, "phase_id", "is required")
	v.OneOf("priority", t.Priority, models.TaskPriorities...)
	v.OneOf("status", t.Status, models.TaskStatuses...)
	v.Check(!t.StartDate.IsZero(), "start_date", "is required")
	v.Check(!t.DueDate.IsZero(), "due_date", "is required")
	if !t.StartDate.IsZero() && !t.DueDate.IsZero() {
		v.Check(!t.DueDate.Before(t.StartDate), "due_date", "must be on or after the start date")
	}
	v.Check(t.CompletionPct >= 0 && t.CompletionPct <= 100, "completion_pct", "must be between 0 and 100")
	v.Check(t.Weight > 0 && t.Weight <= 10000, "weight", "must be greater than 0 and at most 10000")
	if t.EstimatedHours != nil {
		v.Check(*t.EstimatedHours >= 0 && *t.EstimatedHours < 100000, "estimated_hours", "must be a positive number")
	}
	return v.Err()
}

func taskAuditView(t *models.Task) map[string]any {
	return map[string]any{"title": t.Title, "phase_id": t.PhaseID, "parent_task_id": t.ParentTaskID, "assignee_id": t.AssigneeID, "priority": t.Priority,
		"status": t.Status, "start_date": t.StartDate, "due_date": t.DueDate, "completion_pct": t.CompletionPct, "weight": t.Weight,
		"actual_completion_date": t.ActualCompletionDate, "client_visible": t.ClientVisible, "estimated_hours": t.EstimatedHours}
}

func diffMaps(before, after map[string]any) (map[string]any, map[string]any) {
	b, a := map[string]any{}, map[string]any{}
	for k, av := range after {
		bv := before[k]
		if string(jsonOrNil(av)) != string(jsonOrNil(bv)) {
			b[k], a[k] = bv, av
		}
	}
	return b, a
}

func (s *TaskService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in TaskInput) (*models.Task, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		t, err := repository.TaskByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Task")
		}
		pa, err := requireView(ctx, tx, actor, t.ProjectID)
		if err != nil {
			return httpx.NotFound("Task")
		}
		if pa.Archived {
			return httpx.Conflict("Project is archived")
		}
		isAssignee := t.AssigneeID != nil && *t.AssigneeID == actor.ID
		if !pa.CanManage {
			if !isAssignee {
				return httpx.Forbidden("You can only update tasks assigned to you")
			}
			if !in.staffFieldsOnly() {
				return httpx.Forbidden("You may only change the status and completion of your assigned tasks")
			}
			if in.Status != nil && *in.Status == models.TaskCancelled {
				return httpx.Forbidden("Only the project manager can cancel tasks")
			}
		}
		before := *t
		beforeView := taskAuditView(&before)
		if err := s.apply(t, in); err != nil {
			return err
		}
		datesChanged := !before.StartDate.Equal(t.StartDate) || !before.DueDate.Equal(t.DueDate)
		parentChanged := (before.ParentTaskID == nil) != (t.ParentTaskID == nil) || (before.ParentTaskID != nil && t.ParentTaskID != nil && *before.ParentTaskID != *t.ParentTaskID)
		if before.PhaseID != t.PhaseID || parentChanged {
			if err := s.validateStructure(ctx, tx, t); err != nil {
				return err
			}
		}
		phaseChanged := before.PhaseID != t.PhaseID
		if phaseChanged {
			left, err := repository.CountPhaseTasksExcluding(ctx, tx, before.PhaseID, t.ID)
			if err != nil {
				return err
			}
			if left == 0 {
				return httpx.Unprocessable("VALIDATION_FAILED", "A phase must keep at least one task",
					map[string]any{"phase_id": "moving this task would leave the phase \u201c" + before.PhaseName + "\u201d without any task; add another task to it first"})
			}
		}
		if t.AssigneeID != nil && (before.AssigneeID == nil || *before.AssigneeID != *t.AssigneeID) {
			if err := s.validateAssignee(ctx, tx, actor, t.ProjectID, *t.AssigneeID); err != nil {
				return err
			}
		}
		s.normaliseStatus(t, before.Status)
		// Persist dates through the scheduling engine so dependency rules are enforced server-side.
		newStart, newDue := t.StartDate, t.DueDate
		t.StartDate, t.DueDate = before.StartDate, before.DueDate
		t.UpdatedBy = &actor.ID
		if err := repository.UpdateTask(ctx, tx, t); err != nil {
			return err
		}
		if phaseChanged {
			if err := repository.MoveSubtasks(ctx, tx, t.ID, t.PhaseID); err != nil {
				return err
			}
		}
		if datesChanged {
			if _, err := s.schedule.applyInTx(ctx, tx, actor, t.ProjectID, []DateChange{{TaskID: t.ID, StartDate: newStart, DueDate: newDue}}, in.Cascade); err != nil {
				return err
			}
			t.StartDate, t.DueDate = newStart, newDue
		}
		b, a := diffMaps(beforeView, taskAuditView(t))
		delete(b, "start_date")
		delete(b, "due_date")
		delete(a, "start_date")
		delete(a, "due_date") // recorded by task.schedule_changed
		if len(a) > 0 {
			action := "task.updated"
			switch {
			case before.Status != t.Status && t.Status == models.TaskCompleted:
				action = "task.completed"
			case before.Status != t.Status && t.Status == models.TaskCancelled:
				action = "task.cancelled"
			case (before.AssigneeID == nil) != (t.AssigneeID == nil) || (before.AssigneeID != nil && t.AssigneeID != nil && *before.AssigneeID != *t.AssigneeID):
				action = "task.assigned"
			case before.CompletionPct != t.CompletionPct:
				action = "task.progress_updated"
			}
			if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "task", EntityID: &t.ID, ProjectID: &t.ProjectID, Before: b, After: a}); err != nil {
				return err
			}
		}
		if t.AssigneeID != nil && *t.AssigneeID != actor.ID && (before.AssigneeID == nil || *before.AssigneeID != *t.AssigneeID) {
			if err := enqueue(ctx, tx, EvtTaskAssigned, "task", &t.ID, &t.ProjectID, map[string]any{"assignee_id": t.AssigneeID, "title": t.Title}); err != nil {
				return err
			}
		}
		if before.Status != t.Status && t.Status == models.TaskCompleted {
			if err := enqueue(ctx, tx, EvtTaskCompleted, "task", &t.ID, &t.ProjectID, map[string]any{"title": t.Title, "by": actor.Name, "client_visible": t.ClientVisible}); err != nil {
				return err
			}
		} else if before.CompletionPct != t.CompletionPct {
			if err := enqueue(ctx, tx, EvtTaskProgressChanged, "task", &t.ID, &t.ProjectID, map[string]any{"from": before.CompletionPct, "to": t.CompletionPct}); err != nil {
				return err
			}
		}
		_, err = s.progress.Recalculate(ctx, tx, t.ProjectID, "task_updated")
		return err
	})
	if err != nil {
		return nil, err
	}
	return repository.TaskByID(ctx, s.DB, id)
}

// ---- Dependencies ----

type DependencyInput struct {
	PredecessorID uuid.UUID `json:"predecessor_id"`
	Type          string    `json:"type"`
	LagDays       int       `json:"lag_days"`
	Cascade       bool      `json:"cascade"`
}

func (s *TaskService) AddDependency(ctx context.Context, actor models.Actor, successorID uuid.UUID, in DependencyInput) (*models.Dependency, error) {
	if in.Type == "" {
		in.Type = "FS"
	}
	v := httpx.NewValidator()
	v.OneOf("type", in.Type, models.DependencyTypes...)
	v.Check(in.PredecessorID != uuid.Nil, "predecessor_id", "is required")
	v.Check(in.LagDays >= -365 && in.LagDays <= 365, "lag_days", "must be between -365 and 365")
	if err := v.Err(); err != nil {
		return nil, err
	}
	var dep *models.Dependency
	err := s.tx(ctx, func(tx pgx.Tx) error {
		succ, err := repository.TaskByID(ctx, tx, successorID)
		if err != nil {
			return httpx.NotFound("Task")
		}
		if _, err := requireManage(ctx, tx, actor, succ.ProjectID); err != nil {
			return err
		}
		pred, err := repository.TaskByID(ctx, tx, in.PredecessorID)
		if err != nil || pred.ProjectID != succ.ProjectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Predecessor must be a task in the same project", map[string]any{"predecessor_id": "is invalid"})
		}
		if (pred.ParentTaskID != nil && *pred.ParentTaskID == succ.ID) || (succ.ParentTaskID != nil && *succ.ParentTaskID == pred.ID) {
			return httpx.Unprocessable("INVALID_DEPENDENCY", "A task cannot depend on its own parent or subtask", nil)
		}
		existing, err := repository.ListDependencies(ctx, tx, succ.ProjectID)
		if err != nil {
			return err
		}
		sdeps := make([]SDep, 0, len(existing))
		for _, d := range existing {
			if d.PredecessorID == pred.ID && d.SuccessorID == succ.ID {
				return httpx.Conflict("This dependency already exists")
			}
			sdeps = append(sdeps, SDep{PredecessorID: d.PredecessorID, SuccessorID: d.SuccessorID})
		}
		if WouldCreateCycle(sdeps, pred.ID, succ.ID) {
			return httpx.Unprocessable("CIRCULAR_DEPENDENCY", "This dependency would create a circular chain of tasks", nil)
		}
		dep = &models.Dependency{ProjectID: succ.ProjectID, PredecessorID: pred.ID, SuccessorID: succ.ID, Type: in.Type, LagDays: in.LagDays}
		if err := repository.InsertDependency(ctx, tx, dep, actor.ID); err != nil {
			return err
		}
		if _, err := s.schedule.applyInTx(ctx, tx, actor, succ.ProjectID, nil, in.Cascade, succ.ID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "dependency.created", EntityType: "dependency", EntityID: &dep.ID, ProjectID: &succ.ProjectID,
			After: map[string]any{"predecessor": pred.Title, "successor": succ.Title, "type": dep.Type, "lag_days": dep.LagDays}})
	})
	return dep, err
}

func (s *TaskService) DeleteDependency(ctx context.Context, actor models.Actor, id uuid.UUID) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		dep, err := repository.DependencyByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Dependency")
		}
		if _, err := requireManage(ctx, tx, actor, dep.ProjectID); err != nil {
			return err
		}
		if err := repository.DeleteDependency(ctx, tx, id); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "dependency.deleted", EntityType: "dependency", EntityID: &id, ProjectID: &dep.ProjectID, Before: dep})
	})
}

// ---- Comments ----

func (s *TaskService) Comments(ctx context.Context, actor models.Actor, taskID uuid.UUID) ([]models.TaskComment, error) {
	t, err := repository.TaskByID(ctx, s.DB, taskID)
	if err != nil {
		return nil, httpx.NotFound("Task")
	}
	if _, err := requireView(ctx, s.DB, actor, t.ProjectID); err != nil {
		return nil, httpx.NotFound("Task")
	}
	return repository.ListComments(ctx, s.DB, taskID)
}

func (s *TaskService) AddComment(ctx context.Context, actor models.Actor, taskID uuid.UUID, body string) (*models.TaskComment, error) {
	body = strings.TrimSpace(body)
	if body == "" || len(body) > 5000 {
		return nil, httpx.Unprocessable("VALIDATION_FAILED", "Comment is invalid", map[string]any{"body": "must be 1–5000 characters"})
	}
	var c *models.TaskComment
	err := s.tx(ctx, func(tx pgx.Tx) error {
		t, err := repository.TaskByID(ctx, tx, taskID)
		if err != nil {
			return httpx.NotFound("Task")
		}
		pa, err := requireView(ctx, tx, actor, t.ProjectID)
		if err != nil {
			return httpx.NotFound("Task")
		}
		if pa.Archived {
			return httpx.Conflict("Project is archived")
		}
		c = &models.TaskComment{TaskID: taskID, AuthorID: actor.ID, AuthorName: actor.Name, Body: body}
		if err := repository.InsertComment(ctx, tx, c); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "task.commented", EntityType: "task", EntityID: &taskID, ProjectID: &t.ProjectID,
			Metadata: map[string]any{"comment_id": c.ID}})
	})
	return c, err
}
