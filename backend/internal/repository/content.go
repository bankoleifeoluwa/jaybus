package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/models"
)

// ---- Share links ----

const linkCols = `id, project_id, token_hash, label, password_hash, expires_at, can_view_overview, can_view_schedule, can_view_milestones, can_view_updates,
	can_view_documents, can_view_photos, can_view_reports, can_view_budget, can_approve_milestones, notify_email, notify_milestones, notify_progress,
	notify_delays, notify_reports, notify_documents, notify_updates, last_used_at, use_count, revoked_at, created_by, created_at, updated_at`

func ListLinks(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.ShareLink, error) {
	return list[models.ShareLink](ctx, q, `SELECT `+linkCols+` FROM client_access_links WHERE project_id=$1 ORDER BY created_at DESC`, projectID)
}

func LinkByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.ShareLink, error) {
	return onePtr[models.ShareLink](ctx, q, `SELECT `+linkCols+` FROM client_access_links WHERE id=$1`, id)
}

func LinkByHash(ctx context.Context, q database.DBTX, hash []byte) (*models.ShareLink, error) {
	return onePtr[models.ShareLink](ctx, q, `SELECT `+linkCols+` FROM client_access_links WHERE token_hash=$1`, hash)
}

// ActiveNotifyLinks returns non-revoked, non-expired links with a notification email for a project.
func ActiveNotifyLinks(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.ShareLink, error) {
	return list[models.ShareLink](ctx, q, `SELECT `+linkCols+` FROM client_access_links WHERE project_id=$1 AND revoked_at IS NULL
		AND (expires_at IS NULL OR expires_at > now()) AND notify_email <> ''`, projectID)
}

func InsertLink(ctx context.Context, q database.DBTX, l *models.ShareLink) error {
	return q.QueryRow(ctx, `INSERT INTO client_access_links (project_id, token_hash, label, password_hash, expires_at, can_view_overview, can_view_schedule,
		can_view_milestones, can_view_updates, can_view_documents, can_view_photos, can_view_reports, can_view_budget, can_approve_milestones, notify_email,
		notify_milestones, notify_progress, notify_delays, notify_reports, notify_documents, notify_updates, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22) RETURNING id, created_at, updated_at`,
		l.ProjectID, l.TokenHash, l.Label, l.PasswordHash, l.ExpiresAt, l.CanViewOverview, l.CanViewSchedule, l.CanViewMilestones, l.CanViewUpdates,
		l.CanViewDocuments, l.CanViewPhotos, l.CanViewReports, l.CanViewBudget, l.CanApproveMilestones, l.NotifyEmail, l.NotifyMilestones, l.NotifyProgress,
		l.NotifyDelays, l.NotifyReports, l.NotifyDocuments, l.NotifyUpdates, l.CreatedBy).Scan(&l.ID, &l.CreatedAt, &l.UpdatedAt)
}

func UpdateLink(ctx context.Context, q database.DBTX, l *models.ShareLink) error {
	_, err := q.Exec(ctx, `UPDATE client_access_links SET label=$2, password_hash=$3, expires_at=$4, can_view_overview=$5, can_view_schedule=$6,
		can_view_milestones=$7, can_view_updates=$8, can_view_documents=$9, can_view_photos=$10, can_view_reports=$11, can_view_budget=$12,
		can_approve_milestones=$13, notify_email=$14, notify_milestones=$15, notify_progress=$16, notify_delays=$17, notify_reports=$18,
		notify_documents=$19, notify_updates=$20, token_hash=$21, updated_at=now() WHERE id=$1`,
		l.ID, l.Label, l.PasswordHash, l.ExpiresAt, l.CanViewOverview, l.CanViewSchedule, l.CanViewMilestones, l.CanViewUpdates, l.CanViewDocuments,
		l.CanViewPhotos, l.CanViewReports, l.CanViewBudget, l.CanApproveMilestones, l.NotifyEmail, l.NotifyMilestones, l.NotifyProgress, l.NotifyDelays,
		l.NotifyReports, l.NotifyDocuments, l.NotifyUpdates, l.TokenHash)
	return err
}

func RevokeLink(ctx context.Context, q database.DBTX, id, by uuid.UUID) error {
	if _, err := q.Exec(ctx, `UPDATE client_access_links SET revoked_at=now(), revoked_by=$2, updated_at=now() WHERE id=$1`, id, by); err != nil {
		return err
	}
	_, err := q.Exec(ctx, `UPDATE client_sessions SET revoked_at=now() WHERE link_id=$1 AND revoked_at IS NULL`, id)
	return err
}

func RevokeLinkSessions(ctx context.Context, q database.DBTX, linkID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE client_sessions SET revoked_at=now() WHERE link_id=$1 AND revoked_at IS NULL`, linkID)
	return err
}

func MarkLinkUsed(ctx context.Context, q database.DBTX, id uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE client_access_links SET last_used_at=now(), use_count=use_count+1 WHERE id=$1`, id)
	return err
}

// ---- Client sessions ----

func InsertClientSession(ctx context.Context, q database.DBTX, linkID uuid.UUID, hash []byte, expires time.Time, ip, ua string) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `INSERT INTO client_sessions (link_id, token_hash, expires_at, ip, user_agent) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		linkID, hash, expires, ip, ua).Scan(&id)
	return id, err
}

type ClientSessionLink struct {
	SessionID        uuid.UUID `db:"session_id"`
	SessionExpiresAt time.Time `db:"session_expires_at"`
	models.ShareLink
}

// ClientSessionByHash resolves a portal session together with its link. Revocation is checked by the caller.
func ClientSessionByHash(ctx context.Context, q database.DBTX, hash []byte) (*ClientSessionLink, error) {
	return onePtr[ClientSessionLink](ctx, q, `SELECT s.id AS session_id, s.expires_at AS session_expires_at,
		l.id, l.project_id, l.token_hash, l.label, l.password_hash, l.expires_at, l.can_view_overview, l.can_view_schedule, l.can_view_milestones, l.can_view_updates,
		l.can_view_documents, l.can_view_photos, l.can_view_reports, l.can_view_budget, l.can_approve_milestones, l.notify_email, l.notify_milestones, l.notify_progress,
		l.notify_delays, l.notify_reports, l.notify_documents, l.notify_updates, l.last_used_at, l.use_count, l.revoked_at, l.created_by, l.created_at, l.updated_at
		FROM client_sessions s JOIN client_access_links l ON l.id = s.link_id WHERE s.token_hash=$1 AND s.revoked_at IS NULL`, hash)
}

func RevokeClientSession(ctx context.Context, q database.DBTX, hash []byte) error {
	_, err := q.Exec(ctx, `UPDATE client_sessions SET revoked_at=now() WHERE token_hash=$1`, hash)
	return err
}

func InsertAccessLog(ctx context.Context, q database.DBTX, linkID, sessionID *uuid.UUID, event, detail, ip, ua string) error {
	_, err := q.Exec(ctx, `INSERT INTO client_access_logs (link_id, session_id, event, detail, ip, user_agent) VALUES ($1,$2,$3,$4,$5,$6)`,
		linkID, sessionID, event, detail, ip, ua)
	return err
}

func ListAccessLogs(ctx context.Context, q database.DBTX, linkID uuid.UUID, limit int) ([]models.AccessLog, error) {
	return list[models.AccessLog](ctx, q, `SELECT id, link_id, event, detail, ip, user_agent, created_at FROM client_access_logs WHERE link_id=$1 ORDER BY created_at DESC LIMIT $2`, linkID, limit)
}

// ---- Documents ----

const documentSelect = `SELECT d.id, d.project_id, d.phase_id, d.task_id, d.milestone_id, d.expense_id, d.category, d.title, d.description, d.original_filename,
	d.content_type, d.size_bytes, d.storage_key, d.checksum_sha256, d.client_visible, d.published_at, d.uploaded_by, u.full_name AS uploaded_by_name,
	d.created_at, d.updated_at FROM documents d JOIN users u ON u.id = d.uploaded_by`

type DocumentFilter struct {
	ProjectID     uuid.UUID
	Category      string
	TaskID        *uuid.UUID
	PhaseID       *uuid.UUID
	MilestoneID   *uuid.UUID
	ExpenseID     *uuid.UUID
	ClientVisible *bool
	ImagesOnly    bool
	ExcludeImages bool
	ExcludeExpenseDocs bool
	Since, Until  *time.Time
}

func ListDocuments(ctx context.Context, q database.DBTX, f DocumentFilter) ([]models.Document, error) {
	w := &where{}
	w.add("d.project_id = ?", f.ProjectID)
	w.conds = append(w.conds, "d.deleted_at IS NULL")
	if f.Category != "" {
		w.add("d.category = ?", f.Category)
	}
	if f.TaskID != nil {
		w.add("d.task_id = ?", *f.TaskID)
	}
	if f.PhaseID != nil {
		w.add("d.phase_id = ?", *f.PhaseID)
	}
	if f.MilestoneID != nil {
		w.add("d.milestone_id = ?", *f.MilestoneID)
	}
	if f.ExpenseID != nil {
		w.add("d.expense_id = ?", *f.ExpenseID)
	}
	if f.ExcludeExpenseDocs {
		w.conds = append(w.conds, "d.expense_id IS NULL")
	}
	if f.ClientVisible != nil {
		w.add("d.client_visible = ?", *f.ClientVisible)
	}
	if f.ImagesOnly {
		w.conds = append(w.conds, "d.content_type LIKE 'image/%'")
	}
	if f.ExcludeImages {
		w.conds = append(w.conds, "d.content_type NOT LIKE 'image/%'")
	}
	if f.Since != nil {
		w.add("d.created_at >= ?", *f.Since)
	}
	if f.Until != nil {
		w.add("d.created_at < ?", *f.Until)
	}
	return list[models.Document](ctx, q, documentSelect+` WHERE `+w.sql()+` ORDER BY d.created_at DESC`, w.args...)
}

func DocumentByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Document, error) {
	return onePtr[models.Document](ctx, q, documentSelect+` WHERE d.id=$1 AND d.deleted_at IS NULL`, id)
}

func InsertDocument(ctx context.Context, q database.DBTX, d *models.Document) error {
	return q.QueryRow(ctx, `INSERT INTO documents (project_id, phase_id, task_id, milestone_id, expense_id, category, title, description, original_filename,
		content_type, size_bytes, storage_key, checksum_sha256, client_visible, published_at, uploaded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id, created_at, updated_at`,
		d.ProjectID, d.PhaseID, d.TaskID, d.MilestoneID, d.ExpenseID, d.Category, d.Title, d.Description, d.OriginalFilename, d.ContentType,
		d.SizeBytes, d.StorageKey, d.ChecksumSHA256, d.ClientVisible, d.PublishedAt, d.UploadedBy).Scan(&d.ID, &d.CreatedAt, &d.UpdatedAt)
}

func UpdateDocument(ctx context.Context, q database.DBTX, d *models.Document) error {
	_, err := q.Exec(ctx, `UPDATE documents SET title=$2, description=$3, category=$4, client_visible=$5, published_at=$6, phase_id=$7, task_id=$8,
		milestone_id=$9, updated_at=now() WHERE id=$1`, d.ID, d.Title, d.Description, d.Category, d.ClientVisible, d.PublishedAt, d.PhaseID, d.TaskID, d.MilestoneID)
	return err
}

func SoftDeleteDocument(ctx context.Context, q database.DBTX, id, by uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE documents SET deleted_at=now(), deleted_by=$2, client_visible=false WHERE id=$1`, id, by)
	return err
}

// ---- Project updates ----

const updateSelect = `SELECT pu.id, pu.project_id, pu.title, pu.summary, pu.period_start, pu.period_end, pu.progress_snapshot, pu.completed_activities,
	pu.ongoing_activities, pu.upcoming_activities, pu.challenges, pu.corrective_actions, pu.client_visible, pu.status, pu.published_at, pu.author_id,
	u.full_name AS author_name, pu.created_at, pu.updated_at,
	COALESCE((SELECT array_agg(document_id) FROM project_update_photos WHERE update_id = pu.id), '{}') AS photo_ids
	FROM project_updates pu JOIN users u ON u.id = pu.author_id`

func ListUpdates(ctx context.Context, q database.DBTX, projectID uuid.UUID, publishedClientOnly bool) ([]models.ProjectUpdate, error) {
	sql := updateSelect + ` WHERE pu.project_id=$1`
	if publishedClientOnly {
		sql += ` AND pu.status='PUBLISHED' AND pu.client_visible`
	}
	return list[models.ProjectUpdate](ctx, q, sql+` ORDER BY pu.period_end DESC, pu.created_at DESC`, projectID)
}

func UpdateByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.ProjectUpdate, error) {
	return onePtr[models.ProjectUpdate](ctx, q, updateSelect+` WHERE pu.id=$1`, id)
}

func InsertUpdate(ctx context.Context, q database.DBTX, u *models.ProjectUpdate) error {
	return q.QueryRow(ctx, `INSERT INTO project_updates (project_id, title, summary, period_start, period_end, progress_snapshot, completed_activities,
		ongoing_activities, upcoming_activities, challenges, corrective_actions, client_visible, status, published_at, author_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id, created_at, updated_at`,
		u.ProjectID, u.Title, u.Summary, u.PeriodStart, u.PeriodEnd, u.ProgressSnapshot, u.CompletedActivities, u.OngoingActivities, u.UpcomingActivities,
		u.Challenges, u.CorrectiveActions, u.ClientVisible, u.Status, u.PublishedAt, u.AuthorID).Scan(&u.ID, &u.CreatedAt, &u.UpdatedAt)
}

func SaveUpdate(ctx context.Context, q database.DBTX, u *models.ProjectUpdate) error {
	_, err := q.Exec(ctx, `UPDATE project_updates SET title=$2, summary=$3, period_start=$4, period_end=$5, progress_snapshot=$6, completed_activities=$7,
		ongoing_activities=$8, upcoming_activities=$9, challenges=$10, corrective_actions=$11, client_visible=$12, status=$13, published_at=$14, updated_at=now()
		WHERE id=$1`, u.ID, u.Title, u.Summary, u.PeriodStart, u.PeriodEnd, u.ProgressSnapshot, u.CompletedActivities, u.OngoingActivities,
		u.UpcomingActivities, u.Challenges, u.CorrectiveActions, u.ClientVisible, u.Status, u.PublishedAt)
	return err
}

func SetUpdatePhotos(ctx context.Context, q database.DBTX, updateID uuid.UUID, docIDs []uuid.UUID) error {
	if _, err := q.Exec(ctx, `DELETE FROM project_update_photos WHERE update_id=$1`, updateID); err != nil {
		return err
	}
	for _, id := range docIDs {
		if _, err := q.Exec(ctx, `INSERT INTO project_update_photos (update_id, document_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, updateID, id); err != nil {
			return err
		}
	}
	return nil
}

// ---- Reports ----

const reportSelect = `SELECT r.id, r.project_id, r.title, r.period_start, r.period_end, r.storage_key, r.size_bytes, r.client_visible, r.published_at,
	r.generated_by, u.full_name AS generated_by_name, r.created_at FROM project_reports r JOIN users u ON u.id = r.generated_by`

func ListReports(ctx context.Context, q database.DBTX, projectID *uuid.UUID, clientOnly bool, visible func(param string) string, viewer uuid.UUID) ([]models.Report, error) {
	w := &where{}
	if projectID != nil {
		w.add("r.project_id = ?", *projectID)
	}
	if clientOnly {
		w.conds = append(w.conds, "r.client_visible AND r.published_at IS NOT NULL")
	}
	if visible != nil {
		w.conds = append(w.conds, "EXISTS (SELECT 1 FROM projects p WHERE p.id = r.project_id AND "+visible(w.arg(viewer))+")")
	}
	return list[models.Report](ctx, q, reportSelect+` WHERE `+w.sql()+` ORDER BY r.created_at DESC LIMIT 500`, w.args...)
}

func ReportByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Report, error) {
	return onePtr[models.Report](ctx, q, reportSelect+` WHERE r.id=$1`, id)
}

func InsertReport(ctx context.Context, q database.DBTX, r *models.Report) error {
	return q.QueryRow(ctx, `INSERT INTO project_reports (project_id, title, period_start, period_end, storage_key, size_bytes, client_visible, published_at, generated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id, created_at`, r.ProjectID, r.Title, r.PeriodStart, r.PeriodEnd, r.StorageKey, r.SizeBytes,
		r.ClientVisible, r.PublishedAt, r.GeneratedBy).Scan(&r.ID, &r.CreatedAt)
}

func SetReportVisibility(ctx context.Context, q database.DBTX, id uuid.UUID, visible bool, publishedAt *time.Time) error {
	_, err := q.Exec(ctx, `UPDATE project_reports SET client_visible=$2, published_at=$3 WHERE id=$1`, id, visible, publishedAt)
	return err
}

// ---- Expenses ----

const expenseSelect = `SELECT e.id, e.project_id, e.category, e.description, e.amount, e.currency, e.transaction_date, e.recorded_by,
	u.full_name AS recorded_by_name, e.created_at, e.voided_at, e.void_reason,
	(SELECT count(*) FROM documents d WHERE d.expense_id = e.id AND d.deleted_at IS NULL) AS document_count
	FROM project_expenses e JOIN users u ON u.id = e.recorded_by`

func ListExpenses(ctx context.Context, q database.DBTX, projectID uuid.UUID) ([]models.Expense, error) {
	return list[models.Expense](ctx, q, expenseSelect+` WHERE e.project_id=$1 ORDER BY e.transaction_date DESC, e.created_at DESC`, projectID)
}

func ExpenseByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.Expense, error) {
	return onePtr[models.Expense](ctx, q, expenseSelect+` WHERE e.id=$1`, id)
}

func InsertExpense(ctx context.Context, q database.DBTX, e *models.Expense) error {
	return q.QueryRow(ctx, `INSERT INTO project_expenses (project_id, category, description, amount, currency, transaction_date, recorded_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`, e.ProjectID, e.Category, e.Description, e.Amount, e.Currency, e.TransactionDate, e.RecordedBy).Scan(&e.ID, &e.CreatedAt)
}

func VoidExpense(ctx context.Context, q database.DBTX, id, by uuid.UUID, reason string) error {
	_, err := q.Exec(ctx, `UPDATE project_expenses SET voided_at=now(), voided_by=$2, void_reason=$3 WHERE id=$1`, id, by, reason)
	return err
}

type ExpenseTotals struct {
	Total      float64            `json:"total"`
	ByCategory map[string]float64 `json:"by_category"`
}

func SumExpenses(ctx context.Context, q database.DBTX, projectID uuid.UUID, currency string) (*ExpenseTotals, error) {
	rows, err := q.Query(ctx, `SELECT category, COALESCE(sum(amount),0)::float8 FROM project_expenses WHERE project_id=$1 AND currency=$2 AND voided_at IS NULL GROUP BY category`, projectID, currency)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	t := &ExpenseTotals{ByCategory: map[string]float64{}}
	for rows.Next() {
		var c string
		var v float64
		if err := rows.Scan(&c, &v); err != nil {
			return nil, err
		}
		t.ByCategory[c] = v
		t.Total += v
	}
	return t, rows.Err()
}

// ---- Notifications ----

func InsertNotification(ctx context.Context, q database.DBTX, n *models.Notification) error {
	return q.QueryRow(ctx, `INSERT INTO notifications (user_id, type, title, body, project_id, entity_type, entity_id) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at`,
		n.UserID, n.Type, n.Title, n.Body, n.ProjectID, n.EntityType, n.EntityID).Scan(&n.ID, &n.CreatedAt)
}

func ListNotifications(ctx context.Context, q database.DBTX, userID uuid.UUID, unreadOnly bool, limit, offset int) ([]models.Notification, int, int, error) {
	cond := "user_id=$1"
	if unreadOnly {
		cond += " AND read_at IS NULL"
	}
	total, err := count(ctx, q, `SELECT count(*) FROM notifications WHERE `+cond, userID)
	if err != nil {
		return nil, 0, 0, err
	}
	unread, err := count(ctx, q, `SELECT count(*) FROM notifications WHERE user_id=$1 AND read_at IS NULL`, userID)
	if err != nil {
		return nil, 0, 0, err
	}
	out, err := list[models.Notification](ctx, q, `SELECT id, user_id, type, title, body, project_id, entity_type, entity_id, read_at, created_at
		FROM notifications WHERE `+cond+` ORDER BY created_at DESC LIMIT $2 OFFSET $3`, userID, limit, offset)
	return out, total, unread, err
}

func MarkNotificationRead(ctx context.Context, q database.DBTX, userID, id uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, `UPDATE notifications SET read_at=COALESCE(read_at, now()) WHERE id=$1 AND user_id=$2`, id, userID)
	return tag.RowsAffected() > 0, err
}

func MarkAllNotificationsRead(ctx context.Context, q database.DBTX, userID uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE notifications SET read_at=now() WHERE user_id=$1 AND read_at IS NULL`, userID)
	return err
}

type NotificationPreference struct {
	Type  string `db:"type" json:"type"`
	InApp bool   `db:"in_app" json:"in_app"`
	Email bool   `db:"email" json:"email"`
}

func ListPreferences(ctx context.Context, q database.DBTX, userID uuid.UUID) ([]NotificationPreference, error) {
	return list[NotificationPreference](ctx, q, `SELECT type, in_app, email FROM notification_preferences WHERE user_id=$1`, userID)
}

func UpsertPreference(ctx context.Context, q database.DBTX, userID uuid.UUID, p NotificationPreference) error {
	_, err := q.Exec(ctx, `INSERT INTO notification_preferences (user_id, type, in_app, email) VALUES ($1,$2,$3,$4)
		ON CONFLICT (user_id, type) DO UPDATE SET in_app=EXCLUDED.in_app, email=EXCLUDED.email`, userID, p.Type, p.InApp, p.Email)
	return err
}

func InsertEmail(ctx context.Context, q database.DBTX, eventID *uuid.UUID, to, subject, body string) error {
	_, err := q.Exec(ctx, `INSERT INTO email_deliveries (outbox_event_id, to_address, subject, body_text) VALUES ($1,$2,$3,$4)`, eventID, to, subject, body)
	return err
}
