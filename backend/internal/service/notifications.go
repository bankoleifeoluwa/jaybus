package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

type NotificationService struct{ *Deps }

// Notification types users can configure.
var NotificationTypes = []string{
	"TASK_ASSIGNED", "TASK_COMPLETED", "MILESTONE_COMPLETED", "MILESTONE_AWAITING_APPROVAL", "MILESTONE_DECISION",
	"MILESTONE_OVERDUE", "PROJECT_DELAYED", "SCHEDULE_CHANGED", "PROJECT_ASSIGNED", "PROGRESS_CHANGED",
}

func (s *NotificationService) List(ctx context.Context, actor models.Actor, unreadOnly bool, p httpx.Page) ([]models.Notification, int, int, error) {
	return repository.ListNotifications(ctx, s.DB, actor.ID, unreadOnly, p.Size, p.Offset())
}

func (s *NotificationService) MarkRead(ctx context.Context, actor models.Actor, id uuid.UUID) error {
	ok, err := repository.MarkNotificationRead(ctx, s.DB, actor.ID, id)
	if err != nil {
		return err
	}
	if !ok {
		return httpx.NotFound("Notification")
	}
	return nil
}

func (s *NotificationService) MarkAllRead(ctx context.Context, actor models.Actor) error {
	return repository.MarkAllNotificationsRead(ctx, s.DB, actor.ID)
}

func (s *NotificationService) Preferences(ctx context.Context, actor models.Actor) ([]repository.NotificationPreference, error) {
	stored, err := repository.ListPreferences(ctx, s.DB, actor.ID)
	if err != nil {
		return nil, err
	}
	byType := map[string]repository.NotificationPreference{}
	for _, p := range stored {
		byType[p.Type] = p
	}
	out := make([]repository.NotificationPreference, 0, len(NotificationTypes))
	for _, t := range NotificationTypes {
		if p, ok := byType[t]; ok {
			out = append(out, p)
		} else {
			out = append(out, repository.NotificationPreference{Type: t, InApp: true, Email: false})
		}
	}
	return out, nil
}

func (s *NotificationService) SetPreferences(ctx context.Context, actor models.Actor, prefs []repository.NotificationPreference) ([]repository.NotificationPreference, error) {
	valid := map[string]bool{}
	for _, t := range NotificationTypes {
		valid[t] = true
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		for _, p := range prefs {
			if !valid[p.Type] {
				return httpx.Unprocessable("VALIDATION_FAILED", "Unknown notification type", map[string]any{"type": p.Type})
			}
			if err := repository.UpsertPreference(ctx, tx, actor.ID, p); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Preferences(ctx, actor)
}

// ---------------------------------------------------------------------------
// Outbox dispatch: turns domain events into in-app notifications and emails.
// Runs inside the worker's transaction so the event is marked processed atomically with its effects.
// ---------------------------------------------------------------------------

type dispatcher struct {
	s   *NotificationService
	tx  pgx.Tx
	evt models.OutboxEvent
	p   map[string]any
}

func (d *dispatcher) str(k string) string {
	if v, ok := d.p[k].(string); ok {
		return v
	}
	return ""
}

func (d *dispatcher) boolean(k string, def bool) bool {
	if v, ok := d.p[k].(bool); ok {
		return v
	}
	return def
}

func (d *dispatcher) num(k string) float64 {
	if v, ok := d.p[k].(float64); ok {
		return v
	}
	return 0
}

// notifyUser respects the user's preferences for the type.
func (d *dispatcher) notifyUser(ctx context.Context, userID uuid.UUID, typ, title, body string) error {
	u, err := repository.UserByID(ctx, d.tx, userID)
	if err != nil || !u.IsActive {
		return nil
	}
	inApp, email := true, false
	var pi, pe bool
	if err := d.tx.QueryRow(ctx, `SELECT in_app, email FROM notification_preferences WHERE user_id=$1 AND type=$2`, userID, typ).Scan(&pi, &pe); err == nil {
		inApp, email = pi, pe
	}
	if inApp {
		n := &models.Notification{UserID: userID, Type: typ, Title: title, Body: body, ProjectID: d.evt.ProjectID, EntityType: d.evt.AggregateType, EntityID: d.evt.AggregateID}
		if err := repository.InsertNotification(ctx, d.tx, n); err != nil {
			return err
		}
	}
	if email && u.Email != "" && d.s.Cfg.EmailEnabled() {
		link := d.s.Cfg.PublicBaseURL
		if d.evt.ProjectID != nil {
			link += "/projects/" + d.evt.ProjectID.String()
		}
		return repository.InsertEmail(ctx, d.tx, &d.evt.ID, u.Email, title, body+"\n\nOpen: "+link)
	}
	return nil
}

func (d *dispatcher) projectManager(ctx context.Context) (*models.Project, error) {
	if d.evt.ProjectID == nil {
		return nil, nil
	}
	return repository.ProjectByID(ctx, d.tx, *d.evt.ProjectID)
}

func (d *dispatcher) notifyManager(ctx context.Context, typ, title, body string, exclude *uuid.UUID) error {
	p, err := d.projectManager(ctx)
	if err != nil || p == nil || p.ManagerID == nil {
		return err
	}
	if exclude != nil && *exclude == *p.ManagerID {
		return nil
	}
	return d.notifyUser(ctx, *p.ManagerID, typ, title, body)
}

func (d *dispatcher) notifyAdmins(ctx context.Context, typ, title, body string) error {
	rows, err := d.tx.Query(ctx, `SELECT id FROM users WHERE role='SUPER_ADMIN' AND is_active`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := d.notifyUser(ctx, id, typ, title, body); err != nil {
			return err
		}
	}
	return nil
}

// emailClients queues an email to every active share link whose recipient opted into this category.
func (d *dispatcher) emailClients(ctx context.Context, wants func(l *models.ShareLink) bool, subject, body string) error {
	if d.evt.ProjectID == nil || !d.s.Cfg.EmailEnabled() {
		return nil // email not configured: nothing is queued (clients still see changes in the portal)
	}
	links, err := repository.ActiveNotifyLinks(ctx, d.tx, *d.evt.ProjectID)
	if err != nil {
		return err
	}
	st, err := (&SettingsService{d.s.Deps}).Load(ctx, d.tx)
	if err != nil {
		return err
	}
	sent := map[string]bool{}
	for i := range links {
		l := &links[i]
		addr := strings.ToLower(l.NotifyEmail)
		if !wants(l) || sent[addr] {
			continue
		}
		sent[addr] = true
		text := body + "\n\nYou can follow the project using the secure link previously shared with you." +
			"\n\n— " + st.CompanyName + "\n(You are receiving this because notifications are enabled for your project link.)"
		if err := repository.InsertEmail(ctx, d.tx, &d.evt.ID, l.NotifyEmail, subject, text); err != nil {
			return err
		}
	}
	return nil
}

// Dispatch handles one outbox event.
func (s *NotificationService) Dispatch(ctx context.Context, tx pgx.Tx, evt models.OutboxEvent) error {
	d := &dispatcher{s: s, tx: tx, evt: evt, p: map[string]any{}}
	_ = json.Unmarshal(evt.Payload, &d.p)
	var project *models.Project
	if evt.ProjectID != nil {
		p, err := repository.ProjectByID(ctx, tx, *evt.ProjectID)
		if err != nil {
			return nil // project removed; nothing to notify
		}
		project = p
	}
	pname := ""
	if project != nil {
		pname = project.Name
	}
	switch evt.EventType {
	case EvtTaskAssigned:
		if id, err := uuid.Parse(d.str("assignee_id")); err == nil {
			return d.notifyUser(ctx, id, "TASK_ASSIGNED", "New task assigned: "+d.str("title"), fmt.Sprintf("You have been assigned \"%s\" on %s.", d.str("title"), pname))
		}
	case EvtTaskCompleted:
		return d.notifyManager(ctx, "TASK_COMPLETED", "Task completed: "+d.str("title"), fmt.Sprintf("%s completed \"%s\" on %s.", d.str("by"), d.str("title"), pname), nil)
	case EvtProjectManagerAssigned:
		if id, err := uuid.Parse(d.str("manager_id")); err == nil {
			return d.notifyUser(ctx, id, "PROJECT_ASSIGNED", "You are managing "+pname, fmt.Sprintf("You have been assigned as project manager for %s (%s).", pname, project.Reference))
		}
	case EvtMilestoneCompleted:
		if err := d.notifyManager(ctx, "MILESTONE_COMPLETED", "Milestone completed: "+d.str("title"), fmt.Sprintf("Milestone \"%s\" on %s has been completed.", d.str("title"), pname), nil); err != nil {
			return err
		}
		if d.boolean("client_visible", false) {
			return d.emailClients(ctx, func(l *models.ShareLink) bool { return l.NotifyMilestones && l.CanViewMilestones },
				fmt.Sprintf("[%s] Milestone completed: %s", pname, d.str("title")),
				fmt.Sprintf("We are pleased to confirm that the milestone \"%s\" on %s has been completed.", d.str("title"), pname))
		}
	case EvtMilestoneAwaitingApproval:
		if d.boolean("client_visible", false) {
			return d.emailClients(ctx, func(l *models.ShareLink) bool { return l.CanApproveMilestones && l.NotifyMilestones },
				fmt.Sprintf("[%s] Your approval is requested: %s", pname, d.str("title")),
				fmt.Sprintf("The milestone \"%s\" on %s is complete and awaiting your review. Please open the project portal to review the deliverables and record your decision.", d.str("title"), pname))
		}
	case EvtMilestoneDecision:
		verb := map[string]string{"APPROVED": "approved", "REJECTED": "rejected"}[d.str("decision")]
		body := fmt.Sprintf("%s %s the milestone \"%s\" on %s.", d.str("by"), verb, d.str("title"), pname)
		if c := d.str("comments"); c != "" {
			body += "\n\nComments: " + c
		}
		return d.notifyManager(ctx, "MILESTONE_DECISION", "Client "+verb+": "+d.str("title"), body, nil)
	case EvtMilestoneOverdue:
		return d.notifyManager(ctx, "MILESTONE_OVERDUE", "Milestone overdue: "+d.str("title"), fmt.Sprintf("Milestone \"%s\" on %s has passed its target date.", d.str("title"), pname), nil)
	case EvtProjectDelayed:
		if err := d.notifyManager(ctx, "PROJECT_DELAYED", pname+" is delayed", fmt.Sprintf("%s has been flagged as delayed: %s.", pname, d.str("reason")), nil); err != nil {
			return err
		}
		if err := d.notifyAdmins(ctx, "PROJECT_DELAYED", pname+" is delayed", fmt.Sprintf("%s has been flagged as delayed: %s.", pname, d.str("reason"))); err != nil {
			return err
		}
		return d.emailClients(ctx, func(l *models.ShareLink) bool { return l.NotifyDelays && l.CanViewOverview },
			fmt.Sprintf("[%s] Schedule update", pname),
			fmt.Sprintf("Please note that the schedule for %s has changed and the project is currently behind its planned timeline. Your project team will share details and the recovery plan in the next update.", pname))
	case EvtScheduleChanged:
		return nil // reflected in portal via polling; no notification to avoid noise
	case EvtProgressRecalculated:
		// Significant progress change → client email (threshold from settings), tracked per project.
		if project == nil {
			return nil
		}
		st, err := (&SettingsService{s.Deps}).Load(ctx, tx)
		if err != nil {
			return err
		}
		published := d.num("published")
		var last float64
		if err := tx.QueryRow(ctx, `SELECT last_notified_progress FROM projects WHERE id=$1 FOR UPDATE`, project.ID).Scan(&last); err != nil {
			return err
		}
		if math.Abs(published-last) < st.SignificantProgressThreshold {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE projects SET last_notified_progress=$2 WHERE id=$1`, project.ID, published); err != nil {
			return err
		}
		return d.emailClients(ctx, func(l *models.ShareLink) bool { return l.NotifyProgress && l.CanViewOverview },
			fmt.Sprintf("[%s] Progress update: %.0f%% complete", pname, published),
			fmt.Sprintf("%s is now %.0f%% complete.", pname, published))
	case EvtDocumentPublished:
		isImage := d.boolean("is_image", false)
		return d.emailClients(ctx, func(l *models.ShareLink) bool {
			if !l.NotifyDocuments {
				return false
			}
			if isImage {
				return l.CanViewPhotos
			}
			if d.str("category") == "INVOICE" {
				return l.CanViewBudget && l.CanViewDocuments
			}
			return l.CanViewDocuments
		}, fmt.Sprintf("[%s] New %s available", pname, map[bool]string{true: "photograph", false: "document"}[isImage]),
			fmt.Sprintf("A new %s, \"%s\", has been published to the %s project portal.", map[bool]string{true: "photograph", false: "document"}[isImage], d.str("title"), pname))
	case EvtUpdatePublished:
		return d.emailClients(ctx, func(l *models.ShareLink) bool { return l.NotifyUpdates && l.CanViewUpdates },
			fmt.Sprintf("[%s] New project update: %s", pname, d.str("title")),
			fmt.Sprintf("A new project update, \"%s\", has been published for %s.", d.str("title"), pname))
	case EvtReportPublished:
		return d.emailClients(ctx, func(l *models.ShareLink) bool { return l.NotifyReports && l.CanViewReports },
			fmt.Sprintf("[%s] New progress report: %s", pname, d.str("title")),
			fmt.Sprintf("A new progress report, \"%s\", is available for %s.", d.str("title"), pname))
	case EvtTaskProgressChanged:
		return nil
	}
	return nil
}
