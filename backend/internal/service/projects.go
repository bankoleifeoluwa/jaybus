package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

type ProjectService struct {
	*Deps
	progress *ProgressService
	settings *SettingsService
}

type ProjectInput struct {
	Reference      *string      `json:"reference"`
	Name           *string      `json:"name"`
	ClientID       *uuid.UUID   `json:"client_id"`
	Description    *string      `json:"description"`
	ManagerID      *uuid.UUID   `json:"manager_id"`
	StartDate      *models.Date `json:"start_date"`
	PlannedEndDate *models.Date `json:"planned_end_date"`
	ActualEndDate  *models.Date `json:"actual_end_date"`
	ClearActualEnd bool         `json:"clear_actual_end_date"`
	Status         *string      `json:"status"`
	Priority       *string      `json:"priority"`
	Location       *string      `json:"location"`
	Budget         *float64     `json:"budget"`
	Currency       *string      `json:"currency"`
	MemberIDs      []uuid.UUID  `json:"member_ids"`
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

func (s *ProjectService) decorate(p *models.Project) *models.Project {
	p.PublishedProgress = PublishedProgress(p.CalculatedProgress, p.ActiveAdjustment)
	return p
}

func (s *ProjectService) List(ctx context.Context, actor models.Actor, f repository.ProjectFilter) ([]models.Project, int, error) {
	f.ViewerID = actor.ID
	if !actor.IsAdmin() {
		f.VisibleSQL = func(param string) string { return visibleProjectsSQL(actor, param) }
	}
	items, total, err := repository.ListProjects(ctx, s.DB, f)
	if err != nil {
		return nil, 0, err
	}
	canFinance := actor.IsAdmin()
	for i := range items {
		s.decorate(&items[i])
		if !canFinance && (items[i].ManagerID == nil || *items[i].ManagerID != actor.ID) {
			items[i].Budget = 0 // financial data restricted to admins and the project's manager
		}
	}
	return items, total, nil
}

func (s *ProjectService) Get(ctx context.Context, actor models.Actor, id uuid.UUID) (*models.Project, *projectAccess, error) {
	pa, err := requireView(ctx, s.DB, actor, id)
	if err != nil {
		return nil, nil, err
	}
	p, err := repository.ProjectByID(ctx, s.DB, id)
	if err != nil {
		return nil, nil, err
	}
	if !pa.CanManage {
		p.Budget = 0
	}
	return s.decorate(p), pa, nil
}

func (s *ProjectService) validateManager(ctx context.Context, q database.DBTX, id uuid.UUID) error {
	u, err := repository.UserByID(ctx, q, id)
	if err != nil || !u.IsActive || (u.Role != models.RoleProjectManager && u.Role != models.RoleSuperAdmin) {
		return httpx.Unprocessable("VALIDATION_FAILED", "Invalid project manager", map[string]any{"manager_id": "must be an active project manager or administrator"})
	}
	return nil
}

func (s *ProjectService) Create(ctx context.Context, actor models.Actor, in ProjectInput) (*models.Project, error) {
	st, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	switch actor.Role {
	case models.RoleSuperAdmin:
	case models.RoleProjectManager:
		if !st.PMCanCreateProjects {
			return nil, httpx.Forbidden("Company policy does not allow project managers to create projects")
		}
	default:
		return nil, httpx.ErrForbidden
	}
	p := &models.Project{Status: "PLANNED", Priority: "NORMAL", Currency: "USD", CreatedBy: &actor.ID}
	if actor.Role == models.RoleProjectManager {
		p.ManagerID = &actor.ID
	}
	if err := s.apply(p, in, true, actor); err != nil {
		return nil, err
	}
	var id uuid.UUID
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := repository.ClientByID(ctx, tx, p.ClientID); err != nil {
			return httpx.Unprocessable("VALIDATION_FAILED", "Client not found", map[string]any{"client_id": "does not exist"})
		}
		if p.ManagerID != nil {
			if err := s.validateManager(ctx, tx, *p.ManagerID); err != nil {
				return err
			}
		}
		if p.Reference == "" {
			prefix := fmt.Sprintf("PRJ-%d-", s.now().Year())
			n, err := repository.NextProjectSequence(ctx, tx, prefix)
			if err != nil {
				return err
			}
			p.Reference = fmt.Sprintf("%s%04d", prefix, n)
		}
		if err := repository.InsertProject(ctx, tx, p); err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.Conflict("Project reference already exists")
			}
			return err
		}
		id = p.ID
		for _, m := range in.MemberIDs {
			if err := s.addMember(ctx, tx, actor, p.ID, m, ""); err != nil {
				return err
			}
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.created", EntityType: "project", EntityID: &p.ID, ProjectID: &p.ID,
			After: map[string]any{"reference": p.Reference, "name": p.Name, "client_id": p.ClientID, "manager_id": p.ManagerID, "status": p.Status,
				"start_date": p.StartDate, "planned_end_date": p.PlannedEndDate, "budget": p.Budget, "currency": p.Currency}}); err != nil {
			return err
		}
		if p.ManagerID != nil && *p.ManagerID != actor.ID {
			if err := enqueue(ctx, tx, EvtProjectManagerAssigned, "project", &p.ID, &p.ID, map[string]any{"manager_id": p.ManagerID}); err != nil {
				return err
			}
		}
		_, err := s.progress.Recalculate(ctx, tx, p.ID, "project_created")
		return err
	})
	if err != nil {
		return nil, err
	}
	p, _, err = s.Get(ctx, actor, id)
	return p, err
}

func (s *ProjectService) apply(p *models.Project, in ProjectInput, creating bool, actor models.Actor) error {
	v := httpx.NewValidator()
	if in.Reference != nil {
		ref := strings.ToUpper(strings.TrimSpace(*in.Reference))
		if !creating && ref != p.Reference {
			v.Check(false, "reference", "cannot be changed after creation")
		}
		p.Reference = ref
		v.MaxLen("reference", ref, 50)
	}
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
	}
	if in.ClientID != nil {
		p.ClientID = *in.ClientID
	}
	if in.Description != nil {
		p.Description = *in.Description
	}
	if in.ManagerID != nil {
		if !creating && !actor.IsAdmin() && (p.ManagerID == nil || *p.ManagerID != *in.ManagerID) {
			v.Check(false, "manager_id", "only an administrator can change the project manager")
		}
		if creating && actor.Role == models.RoleProjectManager && *in.ManagerID != actor.ID {
			v.Check(false, "manager_id", "project managers create projects they manage")
		}
		id := *in.ManagerID
		p.ManagerID = &id
	}
	if in.StartDate != nil {
		p.StartDate = *in.StartDate
	}
	if in.PlannedEndDate != nil {
		p.PlannedEndDate = *in.PlannedEndDate
	}
	if in.ClearActualEnd {
		p.ActualEndDate = nil
	} else if in.ActualEndDate != nil {
		d := *in.ActualEndDate
		p.ActualEndDate = &d
	}
	if in.Status != nil {
		v.OneOf("status", *in.Status, "DRAFT", "PLANNED", "ACTIVE", "ON_HOLD", "DELAYED", "COMPLETED", "CANCELLED")
		p.Status = *in.Status
	}
	if in.Priority != nil {
		v.OneOf("priority", *in.Priority, models.ProjectPriorities...)
		p.Priority = *in.Priority
	}
	if in.Location != nil {
		p.Location = strings.TrimSpace(*in.Location)
	}
	if in.Budget != nil {
		p.Budget = *in.Budget
		v.Check(p.Budget >= 0 && p.Budget < 1e15, "budget", "must be a non-negative amount")
	}
	if in.Currency != nil {
		p.Currency = strings.ToUpper(strings.TrimSpace(*in.Currency))
	}
	v.Required("name", p.Name)
	v.MaxLen("name", p.Name, 200)
	v.Check(p.ClientID != uuid.Nil, "client_id", "is required")
	v.Check(!p.StartDate.IsZero(), "start_date", "is required")
	v.Check(!p.PlannedEndDate.IsZero(), "planned_end_date", "is required")
	if !p.StartDate.IsZero() && !p.PlannedEndDate.IsZero() {
		v.Check(!p.PlannedEndDate.Before(p.StartDate), "planned_end_date", "must be on or after the start date")
	}
	if p.ActualEndDate != nil {
		v.Check(!p.ActualEndDate.Before(p.StartDate), "actual_end_date", "must be on or after the start date")
	}
	v.Check(currencyRe.MatchString(p.Currency), "currency", "must be a 3-letter ISO currency code")
	if p.Status == "COMPLETED" && p.ActualEndDate == nil {
		d := s.today()
		p.ActualEndDate = &d
	}
	return v.Err()
}

func (s *ProjectService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in ProjectInput) (*models.Project, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, id); err != nil {
			return err
		}
		p, err := repository.ProjectByID(ctx, tx, id)
		if err != nil {
			return err
		}
		before := *p
		if err := s.apply(p, in, false, actor); err != nil {
			return err
		}
		if in.ClientID != nil && before.ClientID != p.ClientID {
			if _, err := repository.ClientByID(ctx, tx, p.ClientID); err != nil {
				return httpx.Unprocessable("VALIDATION_FAILED", "Client not found", map[string]any{"client_id": "does not exist"})
			}
		}
		if p.ManagerID != nil && (before.ManagerID == nil || *before.ManagerID != *p.ManagerID) {
			if err := s.validateManager(ctx, tx, *p.ManagerID); err != nil {
				return err
			}
			if err := enqueue(ctx, tx, EvtProjectManagerAssigned, "project", &p.ID, &p.ID, map[string]any{"manager_id": p.ManagerID}); err != nil {
				return err
			}
		}
		p.UpdatedBy = &actor.ID
		if err := repository.UpdateProject(ctx, tx, p); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.updated", EntityType: "project", EntityID: &p.ID, ProjectID: &p.ID,
			Before: projectAuditView(&before), After: projectAuditView(p)}); err != nil {
			return err
		}
		if before.Budget != p.Budget || before.Currency != p.Currency {
			if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.budget_changed", EntityType: "project", EntityID: &p.ID, ProjectID: &p.ID,
				Before: map[string]any{"budget": before.Budget, "currency": before.Currency}, After: map[string]any{"budget": p.Budget, "currency": p.Currency}}); err != nil {
				return err
			}
		}
		if !before.StartDate.Equal(p.StartDate) || !before.PlannedEndDate.Equal(p.PlannedEndDate) {
			if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.deadline_changed", EntityType: "project", EntityID: &p.ID, ProjectID: &p.ID,
				Before: map[string]any{"start_date": before.StartDate, "planned_end_date": before.PlannedEndDate},
				After:  map[string]any{"start_date": p.StartDate, "planned_end_date": p.PlannedEndDate}}); err != nil {
				return err
			}
			if err := enqueue(ctx, tx, EvtScheduleChanged, "project", &p.ID, &p.ID, map[string]any{"planned_end_date": p.PlannedEndDate, "previous_end_date": before.PlannedEndDate}); err != nil {
				return err
			}
		}
		if before.Status != p.Status && p.Status == "DELAYED" {
			if err := enqueue(ctx, tx, EvtProjectDelayed, "project", &p.ID, &p.ID, map[string]any{"reason": "status set to DELAYED"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	p, _, err := s.Get(ctx, actor, id)
	return p, err
}

func projectAuditView(p *models.Project) map[string]any {
	return map[string]any{"name": p.Name, "client_id": p.ClientID, "description": p.Description, "manager_id": p.ManagerID, "start_date": p.StartDate,
		"planned_end_date": p.PlannedEndDate, "actual_end_date": p.ActualEndDate, "status": p.Status, "priority": p.Priority, "location": p.Location,
		"budget": p.Budget, "currency": p.Currency}
}

func (s *ProjectService) SetArchived(ctx context.Context, actor models.Actor, id uuid.UUID, archived bool) (*models.Project, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		pa, err := requireView(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		if !pa.CanManage {
			return httpx.ErrForbidden
		}
		if pa.Archived == archived {
			return httpx.Conflict(map[bool]string{true: "Project is already archived", false: "Project is not archived"}[archived])
		}
		if err := repository.SetProjectArchived(ctx, tx, id, archived, actor.ID); err != nil {
			return err
		}
		action := map[bool]string{true: "project.archived", false: "project.unarchived"}[archived]
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "project", EntityID: &id, ProjectID: &id,
			Before: map[string]any{"status": pa.Status}})
	})
	if err != nil {
		return nil, err
	}
	p, _, err := s.Get(ctx, actor, id)
	return p, err
}

// ---- Members ----

func (s *ProjectService) addMember(ctx context.Context, tx pgx.Tx, actor models.Actor, projectID, userID uuid.UUID, role string) error {
	u, err := repository.UserByID(ctx, tx, userID)
	if err != nil || !u.IsActive {
		return httpx.Unprocessable("VALIDATION_FAILED", "Invalid team member", map[string]any{"user_id": "must be an active employee"})
	}
	existing, err := repository.IsMember(ctx, tx, projectID, userID)
	if err != nil {
		return err
	}
	if err := repository.UpsertMember(ctx, tx, projectID, userID, strings.TrimSpace(role), actor.ID); err != nil {
		return err
	}
	if !existing {
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.member_added", EntityType: "project_member", EntityID: &userID, ProjectID: &projectID,
			After: map[string]any{"user_id": userID, "name": u.FullName, "project_role": role}})
	}
	return nil
}

func (s *ProjectService) Members(ctx context.Context, actor models.Actor, projectID uuid.UUID) ([]models.ProjectMember, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	return repository.ListMembers(ctx, s.DB, projectID)
}

func (s *ProjectService) AddMember(ctx context.Context, actor models.Actor, projectID, userID uuid.UUID, role string) ([]models.ProjectMember, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		return s.addMember(ctx, tx, actor, projectID, userID, role)
	})
	if err != nil {
		return nil, err
	}
	return repository.ListMembers(ctx, s.DB, projectID)
}

func (s *ProjectService) RemoveMember(ctx context.Context, actor models.Actor, projectID, userID uuid.UUID) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := requireManage(ctx, tx, actor, projectID); err != nil {
			return err
		}
		ok, err := repository.DeleteMember(ctx, tx, projectID, userID)
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("Member")
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "project.member_removed", EntityType: "project_member", EntityID: &userID, ProjectID: &projectID})
	})
}

func (s *ProjectService) Activity(ctx context.Context, actor models.Actor, projectID uuid.UUID, p httpx.Page) ([]models.ActivityLog, int, error) {
	if _, err := requireView(ctx, s.DB, actor, projectID); err != nil {
		return nil, 0, err
	}
	return repository.ListActivity(ctx, s.DB, &projectID, "", p.Size, p.Offset())
}

// ---- Overview ----

type ProjectOverview struct {
	Project         *models.Project        `json:"project"`
	Progress        *ProgressView          `json:"progress"`
	TaskCounts      map[string]int         `json:"task_counts"`
	OverdueTasks    []models.Task          `json:"overdue_tasks"`
	UpcomingMilestones []models.Milestone  `json:"upcoming_milestones"`
	MilestoneCounts map[string]int         `json:"milestone_counts"`
	Members         []models.ProjectMember `json:"members"`
	Budget          *BudgetSummary         `json:"budget,omitempty"`
	Baseline        *models.Baseline       `json:"baseline"`
	RecentActivity  []models.ActivityLog   `json:"recent_activity"`
	Permissions     map[string]bool        `json:"permissions"`
}

func (s *ProjectService) Overview(ctx context.Context, actor models.Actor, id uuid.UUID, expenses *ExpenseService) (*ProjectOverview, error) {
	p, pa, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	full, err := repository.ProjectByID(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	ov := &ProjectOverview{Project: p, TaskCounts: map[string]int{}, MilestoneCounts: map[string]int{}, OverdueTasks: []models.Task{}, UpcomingMilestones: []models.Milestone{}}
	if ov.Progress, err = s.progress.View(ctx, s.DB, full); err != nil {
		return nil, err
	}
	tasks, err := repository.ListProjectTasks(ctx, s.DB, id)
	if err != nil {
		return nil, err
	}
	today := s.today()
	for _, t := range tasks {
		ov.TaskCounts[t.Status]++
		if t.Active() && t.DueDate.Before(today) {
			t.IsOverdue = true
			ov.OverdueTasks = append(ov.OverdueTasks, t)
		}
	}
	ms, err := repository.ListMilestones(ctx, s.DB, id, false)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		ov.MilestoneCounts[m.Status]++
		if m.ActualCompletionDate == nil && len(ov.UpcomingMilestones) < 5 {
			ov.UpcomingMilestones = append(ov.UpcomingMilestones, m)
		}
	}
	if ov.Members, err = repository.ListMembers(ctx, s.DB, id); err != nil {
		return nil, err
	}
	bl, err := repository.CurrentBaseline(ctx, s.DB, id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	ov.Baseline = bl
	if pa.CanManage {
		if ov.Budget, err = expenses.summary(ctx, s.DB, full); err != nil {
			return nil, err
		}
	}
	if ov.RecentActivity, _, err = repository.ListActivity(ctx, s.DB, &id, "", 10, 0); err != nil {
		return nil, err
	}
	ov.Permissions = map[string]bool{"manage": pa.CanManage && !pa.Archived, "finance": pa.CanManage, "archive": pa.CanManage}
	return ov, nil
}

// FlagDelayed moves ACTIVE projects whose forecast completion is later than plan to DELAYED (system action).
func (s *ProjectService) FlagDelayed(ctx context.Context) error {
	rows, err := s.DB.Query(ctx, `SELECT id FROM projects WHERE status='ACTIVE' AND archived_at IS NULL`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := s.tx(ctx, func(tx pgx.Tx) error {
			if err := repository.LockProject(ctx, tx, id); err != nil {
				return err
			}
			p, err := repository.ProjectByID(ctx, tx, id)
			if err != nil || p.Status != "ACTIVE" {
				return err
			}
			v, err := s.progress.View(ctx, tx, p)
			if err != nil {
				return err
			}
			if v.ForecastSlipDays <= 0 {
				return nil
			}
			if _, err := tx.Exec(ctx, `UPDATE projects SET status='DELAYED', updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			reason := fmt.Sprintf("forecast completion %s is %d day(s) after the planned date", v.ForecastEndDate, v.ForecastSlipDays)
			if err := writeAudit(ctx, tx, auditEntry{ActorName: "System", Action: "project.auto_delayed", EntityType: "project", EntityID: &id, ProjectID: &id,
				Before: map[string]any{"status": "ACTIVE"}, After: map[string]any{"status": "DELAYED"}, Metadata: map[string]any{"reason": reason}}); err != nil {
				return err
			}
			return enqueue(ctx, tx, EvtProjectDelayed, "project", &id, &id, map[string]any{"reason": reason})
		})
		if err != nil {
			return err
		}
	}
	return nil
}
