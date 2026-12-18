package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/models"
)

// ---- Phases ----

const phaseCols = `id, project_id, name, description, sequence, start_date, end_date, weight, status, created_at, updated_at`

func ListPhases(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.Phase, error) {
	return list[models.Phase](ctx, q, `SELECT `+phaseCols+` FROM project_phases WHERE project_id=$1 ORDER BY sequence, created_at`, projectID)
}

func PhaseByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Phase, error) {
	return onePtr[models.Phase](ctx, q, `SELECT `+phaseCols+` FROM project_phases WHERE id=$1`, id)
}

func InsertPhase(ctx context.Context, q database.DBTX, p *models.Phase) error {
	return q.QueryRow(ctx, `INSERT INTO project_phases (project_id, name, description, sequence, start_date, end_date, weight, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id, created_at, updated_at`,
		p.ProjectID, p.Name, p.Description, p.Sequence, p.StartDate, p.EndDate, p.Weight, p.Status).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
}

func UpdatePhase(ctx context.Context, q database.DBTX, p *models.Phase) error {
	return q.QueryRow(ctx, `UPDATE project_phases SET name=$2, description=$3, sequence=$4, start_date=$5, end_date=$6, weight=$7, status=$8, updated_at=now()
		WHERE id=$1 RETURNING updated_at`, p.ID, p.Name, p.Description, p.Sequence, p.StartDate, p.EndDate, p.Weight, p.Status).Scan(&p.UpdatedAt)
}

func DeletePhase(ctx context.Context, q database.DBTX, id uuid.UUID) error {
	_, err := q.Exec(ctx, `DELETE FROM project_phases WHERE id=$1`, id)
	return err
}

func MaxPhaseSequence(ctx context.Context, q database.DBTX, projectID uuid.UUID) (int, error) {
	return count(ctx, q, `SELECT COALESCE(max(sequence), 0) FROM project_phases WHERE project_id=$1`, projectID)
}

// ---- Tasks ----

const taskSelect = `SELECT t.id, t.project_id, t.phase_id, t.parent_task_id, t.title, t.description, t.assignee_id, u.full_name AS assignee_name,
	t.priority, t.status, t.start_date, t.due_date, t.estimated_hours, t.actual_completion_date, t.completion_pct, t.weight, t.sort_order,
	t.client_visible, t.created_by, t.updated_by, t.created_at, t.updated_at, p.name AS project_name, ph.name AS phase_name
	FROM tasks t JOIN projects p ON p.id = t.project_id JOIN project_phases ph ON ph.id = t.phase_id LEFT JOIN users u ON u.id = t.assignee_id`

func TaskByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Task, error) {
	return onePtr[models.Task](ctx, q, taskSelect+` WHERE t.id=$1`, id)
}

func ListProjectTasks(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.Task, error) {
	return list[models.Task](ctx, q, taskSelect+` WHERE t.project_id=$1 ORDER BY ph.sequence, t.parent_task_id NULLS FIRST, t.sort_order, t.start_date, t.created_at`, projectID)
}

type TaskFilter struct {
	ProjectIDs      []uuid.UUID
	AssigneeID      *uuid.UUID
	Statuses        []string
	OverdueAsOf     *models.Date
	DueBefore       *models.Date
	DueAfter        *models.Date
	VisibleSQL      func(param string) string
	ViewerID        uuid.UUID
	ExcludeArchived bool
	Limit           int
}

func ListTasks(ctx context.Context, q database.DBTX, f TaskFilter) ([]models.Task, error) {
	w := &where{}
	if f.VisibleSQL != nil {
		w.conds = append(w.conds, f.VisibleSQL(w.arg(f.ViewerID)))
	}
	if len(f.ProjectIDs) > 0 {
		w.add("t.project_id = ANY(?)", f.ProjectIDs)
	}
	if f.AssigneeID != nil {
		w.add("t.assignee_id = ?", *f.AssigneeID)
	}
	if len(f.Statuses) > 0 {
		w.add("t.status = ANY(?)", f.Statuses)
	}
	if f.OverdueAsOf != nil {
		w.add("t.due_date < ? AND t.status NOT IN ('COMPLETED','CANCELLED')", *f.OverdueAsOf)
	}
	if f.DueBefore != nil {
		w.add("t.due_date <= ?", *f.DueBefore)
	}
	if f.DueAfter != nil {
		w.add("t.due_date >= ?", *f.DueAfter)
	}
	if f.ExcludeArchived {
		w.conds = append(w.conds, "p.archived_at IS NULL")
	}
	if f.Limit == 0 {
		f.Limit = 500
	}
	lim := w.arg(f.Limit)
	return list[models.Task](ctx, q, taskSelect+` WHERE `+w.sql()+` ORDER BY t.due_date, t.priority DESC LIMIT `+lim, w.args...)
}

func InsertTask(ctx context.Context, q database.DBTX, t *models.Task) error {
	return q.QueryRow(ctx, `INSERT INTO tasks (project_id, phase_id, parent_task_id, title, description, assignee_id, priority, status, start_date, due_date,
		estimated_hours, actual_completion_date, completion_pct, weight, sort_order, client_visible, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$17) RETURNING id, created_at, updated_at`,
		t.ProjectID, t.PhaseID, t.ParentTaskID, t.Title, t.Description, t.AssigneeID, t.Priority, t.Status, t.StartDate, t.DueDate,
		t.EstimatedHours, t.ActualCompletionDate, t.CompletionPct, t.Weight, t.SortOrder, t.ClientVisible, t.CreatedBy).Scan(&t.ID, &t.CreatedAt, &t.UpdatedAt)
}

func UpdateTask(ctx context.Context, q database.DBTX, t *models.Task) error {
	return q.QueryRow(ctx, `UPDATE tasks SET phase_id=$2, parent_task_id=$3, title=$4, description=$5, assignee_id=$6, priority=$7, status=$8,
		start_date=$9, due_date=$10, estimated_hours=$11, actual_completion_date=$12, completion_pct=$13, weight=$14, sort_order=$15, client_visible=$16,
		updated_by=$17, updated_at=now() WHERE id=$1 RETURNING updated_at`,
		t.ID, t.PhaseID, t.ParentTaskID, t.Title, t.Description, t.AssigneeID, t.Priority, t.Status, t.StartDate, t.DueDate,
		t.EstimatedHours, t.ActualCompletionDate, t.CompletionPct, t.Weight, t.SortOrder, t.ClientVisible, t.UpdatedBy).Scan(&t.UpdatedAt)
}

func UpdateTaskDates(ctx context.Context, q database.DBTX, id uuid.UUID, start, end models.Date, by uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE tasks SET start_date=$2, due_date=$3, updated_by=$4, updated_at=now() WHERE id=$1`, id, start, end, by)
	return err
}

func CountPhaseTasks(ctx context.Context, q database.DBTX, phaseID uuid.UUID) (int, error) {
	return count(ctx, q, `SELECT count(*) FROM tasks WHERE phase_id=$1`, phaseID)
}

// CountPhaseTasksExcluding counts the tasks in a phase other than taskID and taskID's own subtasks.
func CountPhaseTasksExcluding(ctx context.Context, q database.DBTX, phaseID, taskID uuid.UUID) (int, error) {
	return count(ctx, q, `SELECT count(*) FROM tasks WHERE phase_id=$1 AND id<>$2 AND parent_task_id IS DISTINCT FROM $2`, phaseID, taskID)
}

// MoveSubtasks keeps subtasks in the same phase as their parent.
func MoveSubtasks(ctx context.Context, q database.DBTX, parentID, phaseID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE tasks SET phase_id=$2, updated_at=now() WHERE parent_task_id=$1 AND phase_id<>$2`, parentID, phaseID)
	return err
}

func CountSubtasks(ctx context.Context, q database.DBTX, taskID uuid.UUID) (int, error) {
	return count(ctx, q, `SELECT count(*) FROM tasks WHERE parent_task_id=$1`, taskID)
}

// ---- Dependencies ----

func ListDependencies(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.Dependency, error) {
	return list[models.Dependency](ctx, q, `SELECT id, project_id, predecessor_id, successor_id, type, lag_days, created_at FROM task_dependencies WHERE project_id=$1`, projectID)
}

func DependencyByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Dependency, error) {
	return onePtr[models.Dependency](ctx, q, `SELECT id, project_id, predecessor_id, successor_id, type, lag_days, created_at FROM task_dependencies WHERE id=$1`, id)
}

func InsertDependency(ctx context.Context, q database.DBTX, dep *models.Dependency, by uuid.UUID) error {
	return q.QueryRow(ctx, `INSERT INTO task_dependencies (project_id, predecessor_id, successor_id, type, lag_days, created_by) VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id, created_at`, dep.ProjectID, dep.PredecessorID, dep.SuccessorID, dep.Type, dep.LagDays, by).Scan(&dep.ID, &dep.CreatedAt)
}

func DeleteDependency(ctx context.Context, q database.DBTX, id uuid.UUID) error {
	_, err := q.Exec(ctx, `DELETE FROM task_dependencies WHERE id=$1`, id)
	return err
}

// ---- Comments (internal only; never exposed to the portal) ----

func ListComments(ctx context.Context, q database.DBTX, taskID uuid.UUID) ([]models.TaskComment, error) {
	return list[models.TaskComment](ctx, q, `SELECT c.id, c.task_id, c.author_id, u.full_name AS author_name, c.body, c.created_at
		FROM task_comments c JOIN users u ON u.id = c.author_id WHERE c.task_id=$1 ORDER BY c.created_at`, taskID)
}

func InsertComment(ctx context.Context, q database.DBTX, c *models.TaskComment) error {
	return q.QueryRow(ctx, `INSERT INTO task_comments (task_id, author_id, body) VALUES ($1,$2,$3) RETURNING id, created_at`, c.TaskID, c.AuthorID, c.Body).Scan(&c.ID, &c.CreatedAt)
}

// ---- Milestones ----

const milestoneSelect = `SELECT m.id, m.project_id, m.phase_id, m.title, m.description, m.target_date, m.actual_completion_date, m.status,
	m.responsible_id, u.full_name AS responsible_name, m.completion_notes, m.client_visible, m.requires_approval, m.created_by, m.created_at, m.updated_at,
	ph.name AS phase_name
	FROM milestones m LEFT JOIN users u ON u.id = m.responsible_id LEFT JOIN project_phases ph ON ph.id = m.phase_id`

func ListMilestones(ctx context.Context, q database.DBTX, projectID uuid.UUID, clientVisibleOnly bool) ([]models.Milestone, error) {
	sql := milestoneSelect + ` WHERE m.project_id=$1`
	if clientVisibleOnly {
		sql += ` AND m.client_visible`
	}
	return list[models.Milestone](ctx, q, sql+` ORDER BY m.target_date, m.created_at`, projectID)
}

func MilestoneByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Milestone, error) {
	return onePtr[models.Milestone](ctx, q, milestoneSelect+` WHERE m.id=$1`, id)
}

func InsertMilestone(ctx context.Context, q database.DBTX, m *models.Milestone) error {
	return q.QueryRow(ctx, `INSERT INTO milestones (project_id, phase_id, title, description, target_date, actual_completion_date, status, responsible_id,
		completion_notes, client_visible, requires_approval, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id, created_at, updated_at`,
		m.ProjectID, m.PhaseID, m.Title, m.Description, m.TargetDate, m.ActualCompletionDate, m.Status, m.ResponsibleID, m.CompletionNotes,
		m.ClientVisible, m.RequiresApproval, m.CreatedBy).Scan(&m.ID, &m.CreatedAt, &m.UpdatedAt)
}

func UpdateMilestone(ctx context.Context, q database.DBTX, m *models.Milestone) error {
	return q.QueryRow(ctx, `UPDATE milestones SET phase_id=$2, title=$3, description=$4, target_date=$5, actual_completion_date=$6, status=$7, responsible_id=$8,
		completion_notes=$9, client_visible=$10, requires_approval=$11, updated_at=now() WHERE id=$1 RETURNING updated_at`,
		m.ID, m.PhaseID, m.Title, m.Description, m.TargetDate, m.ActualCompletionDate, m.Status, m.ResponsibleID, m.CompletionNotes,
		m.ClientVisible, m.RequiresApproval).Scan(&m.UpdatedAt)
}

// MarkOverdueMilestones flips PENDING/IN_PROGRESS milestones past their target date to OVERDUE and returns them.
func MarkOverdueMilestones(ctx context.Context, q database.DBTX, today models.Date) ([]models.Milestone, error) {
	return list[models.Milestone](ctx, q, `WITH upd AS (
		UPDATE milestones SET status='OVERDUE', updated_at=now() WHERE status IN ('PENDING','IN_PROGRESS') AND target_date < $1 RETURNING *)
		SELECT upd.id, upd.project_id, upd.title, upd.target_date, upd.status, upd.responsible_id, upd.client_visible FROM upd`, today)
}

// ---- Approvals ----

const approvalCols = `id, project_id, milestone_id, status, requested_by, requested_at, decided_at, decided_by_name, comments`

func ListApprovals(ctx context.Context, q database.DBTX, milestoneID uuid.UUID) ([]models.Approval, error) {
	return list[models.Approval](ctx, q, `SELECT `+approvalCols+` FROM project_approvals WHERE milestone_id=$1 ORDER BY requested_at DESC`, milestoneID)
}

func PendingApproval(ctx context.Context, q database.DBTX, milestoneID uuid.UUID) (*models.Approval, error) {
	return onePtr[models.Approval](ctx, q, `SELECT `+approvalCols+` FROM project_approvals WHERE milestone_id=$1 AND status='PENDING'`, milestoneID)
}

func InsertApproval(ctx context.Context, q database.DBTX, projectID, milestoneID uuid.UUID, by uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE project_approvals SET status='SUPERSEDED' WHERE milestone_id=$1 AND status='PENDING'`, milestoneID)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO project_approvals (project_id, milestone_id, requested_by) VALUES ($1,$2,$3)`, projectID, milestoneID, by)
	return err
}

func SupersedePendingApprovals(ctx context.Context, q database.DBTX, milestoneID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE project_approvals SET status='SUPERSEDED' WHERE milestone_id=$1 AND status='PENDING'`, milestoneID)
	return err
}

func DecideApproval(ctx context.Context, q database.DBTX, id uuid.UUID, status, name, comments string, linkID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE project_approvals SET status=$2, decided_at=now(), decided_by_name=$3, comments=$4, decided_via_link=$5 WHERE id=$1`,
		id, status, name, comments, linkID)
	return err
}

// ---- Baselines ----

const baselineSelect = `SELECT b.id, b.project_id, b.version, b.is_current, b.start_date, b.planned_end_date, b.budget, b.currency, b.reason,
	b.approved_by, u.full_name AS approved_by_name, b.created_at FROM project_baselines b JOIN users u ON u.id = b.approved_by`

func CurrentBaseline(ctx context.Context, q database.DBTX, projectID uuid.UUID) (*models.Baseline, error) {
	return onePtr[models.Baseline](ctx, q, baselineSelect+` WHERE b.project_id=$1 AND b.is_current`, projectID)
}

func ListBaselines(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.Baseline, error) {
	return list[models.Baseline](ctx, q, baselineSelect+` WHERE b.project_id=$1 ORDER BY b.version DESC`, projectID)
}

func BaselineItems(ctx context.Context, q database.DBTX, baselineID uuid.UUID) ([]models.BaselineItem, error) {
	return list[models.BaselineItem](ctx, q, `SELECT baseline_id, item_type, item_id, parent_id, name, start_date, end_date, weight FROM baseline_items WHERE baseline_id=$1`, baselineID)
}

func InsertBaseline(ctx context.Context, q database.DBTX, b *models.Baseline) error {
	if _, err := q.Exec(ctx, `UPDATE project_baselines SET is_current=false WHERE project_id=$1 AND is_current`, b.ProjectID); err != nil {
		return err
	}
	return q.QueryRow(ctx, `INSERT INTO project_baselines (project_id, version, is_current, start_date, planned_end_date, budget, currency, reason, approved_by)
		VALUES ($1, COALESCE((SELECT max(version) FROM project_baselines WHERE project_id=$1), 0) + 1, true, $2,$3,$4,$5,$6,$7) RETURNING id, version, created_at`,
		b.ProjectID, b.StartDate, b.PlannedEndDate, b.Budget, b.Currency, b.Reason, b.ApprovedBy).Scan(&b.ID, &b.Version, &b.CreatedAt)
}

func InsertBaselineItem(ctx context.Context, q database.DBTX, it models.BaselineItem) error {
	_, err := q.Exec(ctx, `INSERT INTO baseline_items (baseline_id, item_type, item_id, parent_id, name, start_date, end_date, weight) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		it.BaselineID, it.ItemType, it.ItemID, it.ParentID, it.Name, it.StartDate, it.EndDate, it.Weight)
	return err
}

// ---- Progress adjustments ----

const adjustmentSelect = `SELECT a.id, a.project_id, a.calculated_progress, a.adjustment, a.resulting_progress, a.reason, a.created_by,
	u.full_name AS created_by_name, a.created_at, a.reversed_at, a.reversed_by, a.reversal_reason
	FROM progress_adjustments a JOIN users u ON u.id = a.created_by`

func ListAdjustments(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.ProgressAdjustment, error) {
	return list[models.ProgressAdjustment](ctx, q, adjustmentSelect+` WHERE a.project_id=$1 ORDER BY a.created_at DESC`, projectID)
}

func AdjustmentByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.ProgressAdjustment, error) {
	return onePtr[models.ProgressAdjustment](ctx, q, adjustmentSelect+` WHERE a.id=$1`, id)
}

func ActiveAdjustment(ctx context.Context, q database.DBTX, projectID uuid.UUID) (float64, *time.Time, error) {
	var adj float64
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT adjustment FROM progress_adjustments WHERE project_id=$1 AND reversed_at IS NULL ORDER BY created_at DESC LIMIT 1), 0),
		(SELECT created_at FROM progress_adjustments WHERE project_id=$1 AND reversed_at IS NULL ORDER BY created_at DESC LIMIT 1)`, projectID).Scan(&adj, &at)
	return adj, at, err
}

func InsertAdjustment(ctx context.Context, q database.DBTX, a *models.ProgressAdjustment) error {
	return q.QueryRow(ctx, `INSERT INTO progress_adjustments (project_id, calculated_progress, adjustment, resulting_progress, reason, created_by)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id, created_at`, a.ProjectID, a.CalculatedProgress, a.Adjustment, a.ResultingProgress, a.Reason, a.CreatedBy).Scan(&a.ID, &a.CreatedAt)
}

func ReverseAdjustment(ctx context.Context, q database.DBTX, id, by uuid.UUID, reason string) error {
	_, err := q.Exec(ctx, `UPDATE progress_adjustments SET reversed_at=now(), reversed_by=$2, reversal_reason=$3 WHERE id=$1`, id, by, reason)
	return err
}

func SetCalculatedProgress(ctx context.Context, q database.DBTX, projectID uuid.UUID, pct float64) (float64, error) {
	var prev float64
	err := q.QueryRow(ctx, `UPDATE projects p SET calculated_progress=$2, progress_calculated_at=now()
		FROM (SELECT calculated_progress FROM projects WHERE id=$1) old WHERE p.id=$1 RETURNING old.calculated_progress`, projectID, pct).Scan(&prev)
	return prev, err
}
