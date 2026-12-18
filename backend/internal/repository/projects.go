package repository

import (
	"context"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/models"
)

// ---- Clients ----

// contact_* columns describe the primary contact so list views and reports need no extra query.
const clientCols = `c.id, c.name,
	COALESCE((SELECT k.name  FROM client_contacts k WHERE k.client_id = c.id AND k.is_primary), '') AS contact_name,
	COALESCE((SELECT k.email FROM client_contacts k WHERE k.client_id = c.id AND k.is_primary), '') AS contact_email,
	COALESCE((SELECT k.phone FROM client_contacts k WHERE k.client_id = c.id AND k.is_primary), '') AS contact_phone,
	c.address, c.notes, c.is_active, c.created_by, c.created_at, c.updated_at,
	(SELECT count(*) FROM projects p WHERE p.client_id = c.id AND p.archived_at IS NULL) AS project_count,
	(SELECT count(*) FROM client_contacts k WHERE k.client_id = c.id) AS contact_count`

func ClientByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Client, error) {
	return onePtr[models.Client](ctx, q, `SELECT `+clientCols+` FROM clients c WHERE c.id = $1`, id)
}

func ListClients(ctx context.Context, q database.DBTX, search string, active *bool, limit, offset int) ([]models.Client, int, error) {
	w := &where{}
	if search != "" {
		w.add("(c.name ILIKE ? OR EXISTS (SELECT 1 FROM client_contacts k WHERE k.client_id = c.id AND (k.name ILIKE ? OR k.email ILIKE ?)))", "%"+search+"%", "%"+search+"%", "%"+search+"%")
	}
	if active != nil {
		w.add("c.is_active = ?", *active)
	}
	total, err := count(ctx, q, `SELECT count(*) FROM clients c WHERE `+w.sql(), w.args...)
	if err != nil {
		return nil, 0, err
	}
	lim, off := w.arg(limit), w.arg(offset)
	out, err := list[models.Client](ctx, q, `SELECT `+clientCols+` FROM clients c WHERE `+w.sql()+` ORDER BY c.name LIMIT `+lim+` OFFSET `+off, w.args...)
	return out, total, err
}

func InsertClient(ctx context.Context, q database.DBTX, c *models.Client) error {
	return q.QueryRow(ctx, `INSERT INTO clients (name, address, notes, is_active, created_by)
		VALUES ($1,$2,$3,$4,$5) RETURNING id, created_at, updated_at`,
		c.Name, c.Address, c.Notes, c.IsActive, c.CreatedBy).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
}

func UpdateClient(ctx context.Context, q database.DBTX, c *models.Client) error {
	return q.QueryRow(ctx, `UPDATE clients SET name=$2, address=$3, notes=$4, is_active=$5, updated_at=now()
		WHERE id=$1 RETURNING updated_at`, c.ID, c.Name, c.Address, c.Notes, c.IsActive).Scan(&c.UpdatedAt)
}

func ListContacts(ctx context.Context, q database.DBTX, clientID uuid.UUID) ([]models.ClientContact, error) {
	return list[models.ClientContact](ctx, q, `SELECT id, client_id, name, role, email, phone, is_primary, position
		FROM client_contacts WHERE client_id=$1 ORDER BY position`, clientID)
}

// ReplaceContacts stores the given contacts in order; the first becomes the primary contact.
func ReplaceContacts(ctx context.Context, q database.DBTX, clientID uuid.UUID, contacts []models.ClientContact) error {
	if _, err := q.Exec(ctx, `DELETE FROM client_contacts WHERE client_id=$1`, clientID); err != nil {
		return err
	}
	for i, k := range contacts {
		if _, err := q.Exec(ctx, `INSERT INTO client_contacts (client_id, name, role, email, phone, is_primary, position) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			clientID, k.Name, k.Role, k.Email, k.Phone, i == 0, i); err != nil {
			return err
		}
	}
	return nil
}

// ---- Projects ----

const projectSelect = `SELECT p.id, p.reference, p.name, p.client_id, c.name AS client_name, p.description, p.manager_id, u.full_name AS manager_name,
	p.start_date, p.planned_end_date, p.actual_end_date, p.status, p.priority, p.location, p.budget, p.currency,
	p.calculated_progress, p.progress_calculated_at, p.archived_at, p.created_by, p.updated_by, p.created_at, p.updated_at,
	COALESCE((SELECT a.adjustment FROM progress_adjustments a WHERE a.project_id = p.id AND a.reversed_at IS NULL ORDER BY a.created_at DESC LIMIT 1), 0) AS active_adjustment
	FROM projects p JOIN clients c ON c.id = p.client_id LEFT JOIN users u ON u.id = p.manager_id`

func ProjectByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Project, error) {
	return onePtr[models.Project](ctx, q, projectSelect+` WHERE p.id = $1`, id)
}

// ProjectForUpdate locks the project row; used to serialise progress recalculation.
func LockProject(ctx context.Context, q database.DBTX, id uuid.UUID) error {
	_, err := q.Exec(ctx, `SELECT 1 FROM projects WHERE id = $1 FOR UPDATE`, id)
	return err
}

type ProjectFilter struct {
	VisibleSQL      func(param string) string
	ViewerID        uuid.UUID
	Status          []string
	Priority        string
	ClientID        *uuid.UUID
	ManagerID       *uuid.UUID
	Search          string
	IncludeArchived bool
	From, To        *models.Date
	Limit, Offset   int
}

func ListProjects(ctx context.Context, q database.DBTX, f ProjectFilter) ([]models.Project, int, error) {
	w := &where{}
	if f.VisibleSQL != nil {
		w.conds = append(w.conds, f.VisibleSQL(w.arg(f.ViewerID)))
	}
	if len(f.Status) > 0 {
		w.add("p.status = ANY(?)", f.Status)
	}
	if !f.IncludeArchived {
		w.conds = append(w.conds, "p.archived_at IS NULL")
	}
	if f.Priority != "" {
		w.add("p.priority = ?", f.Priority)
	}
	if f.ClientID != nil {
		w.add("p.client_id = ?", *f.ClientID)
	}
	if f.ManagerID != nil {
		w.add("p.manager_id = ?", *f.ManagerID)
	}
	if f.Search != "" {
		w.add("(p.name ILIKE ? OR p.reference ILIKE ? OR c.name ILIKE ?)", "%"+f.Search+"%", "%"+f.Search+"%", "%"+f.Search+"%")
	}
	if f.From != nil {
		w.add("p.planned_end_date >= ?", *f.From)
	}
	if f.To != nil {
		w.add("p.start_date <= ?", *f.To)
	}
	total, err := count(ctx, q, `SELECT count(*) FROM projects p JOIN clients c ON c.id = p.client_id WHERE `+w.sql(), w.args...)
	if err != nil {
		return nil, 0, err
	}
	if f.Limit == 0 {
		f.Limit = 10000
	}
	lim, off := w.arg(f.Limit), w.arg(f.Offset)
	out, err := list[models.Project](ctx, q, projectSelect+` WHERE `+w.sql()+` ORDER BY p.archived_at NULLS FIRST, p.planned_end_date, p.name LIMIT `+lim+` OFFSET `+off, w.args...)
	return out, total, err
}

func InsertProject(ctx context.Context, q database.DBTX, p *models.Project) error {
	return q.QueryRow(ctx, `INSERT INTO projects (reference, name, client_id, description, manager_id, start_date, planned_end_date, status, priority, location, budget, currency, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$13) RETURNING id, created_at, updated_at`,
		p.Reference, p.Name, p.ClientID, p.Description, p.ManagerID, p.StartDate, p.PlannedEndDate, p.Status, p.Priority, p.Location, p.Budget, p.Currency, p.CreatedBy,
	).Scan(&p.ID, &p.CreatedAt, &p.UpdatedAt)
}

func UpdateProject(ctx context.Context, q database.DBTX, p *models.Project) error {
	_, err := q.Exec(ctx, `UPDATE projects SET name=$2, client_id=$3, description=$4, manager_id=$5, start_date=$6, planned_end_date=$7, actual_end_date=$8,
		status=$9, priority=$10, location=$11, budget=$12, currency=$13, updated_by=$14, updated_at=now() WHERE id=$1`,
		p.ID, p.Name, p.ClientID, p.Description, p.ManagerID, p.StartDate, p.PlannedEndDate, p.ActualEndDate, p.Status, p.Priority, p.Location, p.Budget, p.Currency, p.UpdatedBy)
	return err
}

func SetProjectArchived(ctx context.Context, q database.DBTX, id uuid.UUID, archived bool, by uuid.UUID) error {
	if archived {
		_, err := q.Exec(ctx, `UPDATE projects SET status_before_archive = status, status='ARCHIVED', archived_at=now(), updated_by=$2, updated_at=now() WHERE id=$1`, id, by)
		return err
	}
	_, err := q.Exec(ctx, `UPDATE projects SET status = COALESCE(status_before_archive, 'ACTIVE'), status_before_archive = NULL, archived_at=NULL, updated_by=$2, updated_at=now() WHERE id=$1`, id, by)
	return err
}

func NextProjectSequence(ctx context.Context, q database.DBTX, prefix string) (int, error) {
	return count(ctx, q, `SELECT count(*) + 1 FROM projects WHERE reference LIKE $1`, prefix+"%")
}

// ---- Members ----

func ListMembers(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.ProjectMember, error) {
	return list[models.ProjectMember](ctx, q, `SELECT m.project_id, m.user_id, u.full_name, u.email, u.role, u.job_title, m.project_role, m.added_at
		FROM project_members m JOIN users u ON u.id = m.user_id WHERE m.project_id = $1 ORDER BY u.full_name`, projectID)
}

func UpsertMember(ctx context.Context, q database.DBTX, projectID, userID uuid.UUID, role string, by uuid.UUID) error {
	_, err := q.Exec(ctx, `INSERT INTO project_members (project_id, user_id, project_role, added_by) VALUES ($1,$2,$3,$4)
		ON CONFLICT (project_id, user_id) DO UPDATE SET project_role = EXCLUDED.project_role`, projectID, userID, role, by)
	return err
}

func DeleteMember(ctx context.Context, q database.DBTX, projectID, userID uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, `DELETE FROM project_members WHERE project_id=$1 AND user_id=$2`, projectID, userID)
	return tag.RowsAffected() > 0, err
}

func IsMember(ctx context.Context, q database.DBTX, projectID, userID uuid.UUID) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_members WHERE project_id=$1 AND user_id=$2)`, projectID, userID).Scan(&ok)
	return ok, err
}

// ---- Activity ----

func ListActivity(ctx context.Context, q database.DBTX, projectID *uuid.UUID, entityType string, limit, offset int) ([]models.ActivityLog, int, error) {
	w := &where{}
	if projectID != nil {
		w.add("project_id = ?", *projectID)
	}
	if entityType != "" {
		w.add("entity_type = ?", entityType)
	}
	total, err := count(ctx, q, `SELECT count(*) FROM activity_logs WHERE `+w.sql(), w.args...)
	if err != nil {
		return nil, 0, err
	}
	lim, off := w.arg(limit), w.arg(offset)
	out, err := list[models.ActivityLog](ctx, q, `SELECT id, actor_type, actor_id, actor_name, action, entity_type, entity_id, project_id, before_data, after_data, metadata, created_at
		FROM activity_logs WHERE `+w.sql()+` ORDER BY created_at DESC LIMIT `+lim+` OFFSET `+off, w.args...)
	return out, total, err
}
