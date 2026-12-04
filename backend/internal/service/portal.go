package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/security"
)

// PortalService serves the external client portal. Every response is built from explicit public DTOs
// (whitelists) so internal fields — employees, comments, audit metadata, financials — cannot leak by accident.
type PortalService struct {
	*Deps
	progress   *ProgressService
	settings   *SettingsService
	schedule   *ScheduleService
	milestones *MilestoneService
}

// PortalContext is the authenticated portal principal: a share link (and its session).
type PortalContext struct {
	SessionID uuid.UUID
	Link      models.ShareLink
	IP, UA    string
}

var (
	errInvalidLink   = httpx.NewError(http.StatusUnauthorized, "INVALID_LINK", "This project link is invalid")
	errLinkRevoked   = httpx.NewError(http.StatusUnauthorized, "LINK_REVOKED", "This project link has been revoked")
	errLinkExpired   = httpx.NewError(http.StatusUnauthorized, "LINK_EXPIRED", "This project link has expired")
	errPasswordReq   = httpx.NewError(http.StatusUnauthorized, "PASSWORD_REQUIRED", "This project link is password protected")
	errBadPassword   = httpx.NewError(http.StatusUnauthorized, "INVALID_PASSWORD", "The password is incorrect")
	errTooManyTries  = httpx.NewError(http.StatusTooManyRequests, "TOO_MANY_ATTEMPTS", "Too many failed attempts. Try again later.")
	errPortalSession = httpx.NewError(http.StatusUnauthorized, "PORTAL_SESSION_INVALID", "Your portal session has ended. Please reopen your project link.")
	errSectionOff    = httpx.NewError(http.StatusForbidden, "SECTION_DISABLED", "This section is not available for this link")
)

func (s *PortalService) log(ctx context.Context, linkID, sessionID *uuid.UUID, event, detail, ip, ua string) {
	if err := repository.InsertAccessLog(ctx, s.DB, linkID, sessionID, event, detail, ip, truncate(ua, 300)); err != nil {
		s.Log.WarnContext(ctx, "access log failed", "err", err)
	}
}

type ExchangeResult struct {
	SessionToken string
	ExpiresAt    time.Time
}

// Exchange validates a share token (and optional password) and creates a short-lived portal session.
func (s *PortalService) Exchange(ctx context.Context, token, password, ip, ua string) (*ExchangeResult, error) {
	token = strings.TrimSpace(token)
	if len(token) < 40 || len(token) > 100 {
		s.log(ctx, nil, nil, "EXCHANGE_FAILED", "malformed token", ip, ua)
		return nil, errInvalidLink
	}
	l, err := repository.LinkByHash(ctx, s.DB, s.Hasher.Hash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		s.log(ctx, nil, nil, "EXCHANGE_FAILED", "unknown token", ip, ua)
		return nil, errInvalidLink
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if l.RevokedAt != nil {
		s.log(ctx, &l.ID, nil, "EXCHANGE_DENIED", "revoked", ip, ua)
		return nil, errLinkRevoked
	}
	if l.ExpiresAt != nil && !l.ExpiresAt.After(now) {
		s.log(ctx, &l.ID, nil, "EXCHANGE_DENIED", "expired", ip, ua)
		return nil, errLinkExpired
	}
	if l.PasswordHash != nil {
		var fails int
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM client_access_logs WHERE link_id=$1 AND event='PASSWORD_FAILED' AND created_at > now() - interval '15 minutes'`, l.ID).Scan(&fails); err != nil {
			return nil, err
		}
		if fails >= 10 {
			return nil, errTooManyTries
		}
		if password == "" {
			return nil, errPasswordReq
		}
		if ok, _ := security.VerifyPassword(password, *l.PasswordHash); !ok {
			s.log(ctx, &l.ID, nil, "PASSWORD_FAILED", "", ip, ua)
			return nil, errBadPassword
		}
	}
	sessToken, err := security.NewToken()
	if err != nil {
		return nil, err
	}
	exp := now.Add(s.Cfg.PortalTTL)
	if l.ExpiresAt != nil && l.ExpiresAt.Before(exp) {
		exp = *l.ExpiresAt
	}
	var sid uuid.UUID
	err = s.tx(ctx, func(tx pgx.Tx) error {
		var err error
		if sid, err = repository.InsertClientSession(ctx, tx, l.ID, s.Hasher.Hash(sessToken), exp, ip, truncate(ua, 300)); err != nil {
			return err
		}
		if err := repository.MarkLinkUsed(ctx, tx, l.ID); err != nil {
			return err
		}
		return repository.InsertAccessLog(ctx, tx, &l.ID, &sid, "EXCHANGE_SUCCESS", "", ip, truncate(ua, 300))
	})
	if err != nil {
		return nil, err
	}
	return &ExchangeResult{SessionToken: sessToken, ExpiresAt: exp}, nil
}

// Authenticate resolves a portal session and re-validates its link on every request (immediate revocation).
func (s *PortalService) Authenticate(ctx context.Context, sessionToken string) (*PortalContext, error) {
	if sessionToken == "" {
		return nil, errPortalSession
	}
	cs, err := repository.ClientSessionByHash(ctx, s.DB, s.Hasher.Hash(sessionToken))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errPortalSession
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if !cs.SessionExpiresAt.After(now) {
		return nil, errPortalSession
	}
	if cs.RevokedAt != nil {
		return nil, errLinkRevoked
	}
	if cs.ExpiresAt != nil && !cs.ExpiresAt.After(now) {
		return nil, errLinkExpired
	}
	return &PortalContext{SessionID: cs.SessionID, Link: cs.ShareLink}, nil
}

func (s *PortalService) Logout(ctx context.Context, sessionToken string) error {
	if sessionToken == "" {
		return nil
	}
	return repository.RevokeClientSession(ctx, s.DB, s.Hasher.Hash(sessionToken))
}

// ---------------------------------------------------------------------------
// Public DTOs
// ---------------------------------------------------------------------------

type PortalPermissions struct {
	Overview   bool `json:"overview"`
	Schedule   bool `json:"schedule"`
	Milestones bool `json:"milestones"`
	Updates    bool `json:"updates"`
	Documents  bool `json:"documents"`
	Photos     bool `json:"photos"`
	Reports    bool `json:"reports"`
	Budget     bool `json:"budget"`
	Approve    bool `json:"approve"`
}

type PublicPhase struct {
	ID        uuid.UUID    `json:"id"`
	Name      string       `json:"name"`
	Sequence  int          `json:"sequence"`
	StartDate *models.Date `json:"start_date"`
	EndDate   *models.Date `json:"end_date"`
	Status    string       `json:"status"`
	Progress  float64      `json:"progress"`
}

type PublicOverview struct {
	Company         *PublicSettings   `json:"company"`
	Permissions     PortalPermissions `json:"permissions"`
	SessionExpires  *time.Time        `json:"link_expires_at"`
	Project         PublicProject     `json:"project"`
	Details         *PublicDetails    `json:"details,omitempty"`
	ServerTime      time.Time         `json:"server_time"`
}

type PublicProject struct {
	Name       string `json:"name"`
	Reference  string `json:"reference"`
	ClientName string `json:"client_name"`
}

type PublicDetails struct {
	Description       string        `json:"description"`
	Location          string        `json:"location"`
	Status            string        `json:"status"`
	StartDate         models.Date   `json:"start_date"`
	PlannedEndDate    models.Date   `json:"planned_end_date"`
	ForecastEndDate   models.Date   `json:"forecast_end_date"`
	ActualEndDate     *models.Date  `json:"actual_end_date"`
	Progress          float64       `json:"progress"`
	PlannedProgress   float64       `json:"planned_progress"`
	ProgressUpdatedAt *time.Time    `json:"progress_updated_at"`
	Phases            []PublicPhase `json:"phases"`
	MilestonesTotal   int           `json:"milestones_total"`
	MilestonesDone    int           `json:"milestones_done"`
	NextMilestone     *PublicMilestone `json:"next_milestone"`
	AwaitingApproval  int           `json:"awaiting_approval"`
	LastUpdate        *PublicUpdate `json:"latest_update"`
}

type PublicTask struct {
	ID            uuid.UUID   `json:"id"`
	PhaseID       uuid.UUID   `json:"phase_id"`
	ParentTaskID  *uuid.UUID  `json:"parent_task_id"`
	Title         string      `json:"title"`
	Status        string      `json:"status"`
	StartDate     models.Date `json:"start_date"`
	DueDate       models.Date `json:"due_date"`
	CompletionPct int         `json:"completion_pct"`
	IsOverdue     bool        `json:"is_overdue"`
}

type PublicDependency struct {
	PredecessorID uuid.UUID `json:"predecessor_id"`
	SuccessorID   uuid.UUID `json:"successor_id"`
	Type          string    `json:"type"`
}

type PublicBaselineItem struct {
	ItemType  string       `json:"item_type"`
	ItemID    uuid.UUID    `json:"item_id"`
	StartDate *models.Date `json:"start_date"`
	EndDate   *models.Date `json:"end_date"`
}

type PublicSchedule struct {
	StartDate      models.Date          `json:"start_date"`
	PlannedEndDate models.Date          `json:"planned_end_date"`
	ForecastEnd    models.Date          `json:"forecast_end_date"`
	Today          models.Date          `json:"today"`
	Phases         []PublicPhase        `json:"phases"`
	Tasks          []PublicTask         `json:"tasks"`
	Milestones     []PublicMilestone    `json:"milestones"`
	Dependencies   []PublicDependency   `json:"dependencies"`
	Baseline       []PublicBaselineItem `json:"baseline"`
}

type PublicMilestone struct {
	ID                   uuid.UUID        `json:"id"`
	PhaseID              *uuid.UUID       `json:"phase_id"`
	PhaseName            *string          `json:"phase_name"`
	Title                string           `json:"title"`
	Description          string           `json:"description"`
	TargetDate           models.Date      `json:"target_date"`
	ActualCompletionDate *models.Date     `json:"actual_completion_date"`
	Status               string           `json:"status"`
	RequiresApproval     bool             `json:"requires_approval"`
	CompletionNotes      string           `json:"completion_notes"`
	Decision             *PublicDecision  `json:"decision"`
	Deliverables         []PublicDocument `json:"deliverables"`
}

type PublicDecision struct {
	Status    string     `json:"status"`
	DecidedAt *time.Time `json:"decided_at"`
	DecidedBy *string    `json:"decided_by"`
	Comments  string     `json:"comments"`
}

type PublicDocument struct {
	ID          uuid.UUID  `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Filename    string     `json:"filename"`
	ContentType string     `json:"content_type"`
	SizeBytes   int64      `json:"size_bytes"`
	PublishedAt *time.Time `json:"published_at"`
	PreviewURL  string     `json:"preview_url,omitempty"`
}

type PublicUpdate struct {
	ID                  uuid.UUID        `json:"id"`
	Title               string           `json:"title"`
	Summary             string           `json:"summary"`
	PeriodStart         models.Date      `json:"period_start"`
	PeriodEnd           models.Date      `json:"period_end"`
	Progress            float64          `json:"progress"`
	CompletedActivities string           `json:"completed_activities"`
	OngoingActivities   string           `json:"ongoing_activities"`
	UpcomingActivities  string           `json:"upcoming_activities"`
	Challenges          string           `json:"challenges"`
	CorrectiveActions   string           `json:"corrective_actions"`
	PublishedAt         *time.Time       `json:"published_at"`
	Photos              []PublicDocument `json:"photos"`
}

type PublicReport struct {
	ID          uuid.UUID   `json:"id"`
	Title       string      `json:"title"`
	PeriodStart models.Date `json:"period_start"`
	PeriodEnd   models.Date `json:"period_end"`
	SizeBytes   int64       `json:"size_bytes"`
	PublishedAt *time.Time  `json:"published_at"`
}

type PublicBudget struct {
	Currency       string  `json:"currency"`
	ApprovedBudget float64 `json:"approved_budget"`
	Spent          float64 `json:"spent"`
	Remaining      float64 `json:"remaining"`
	Utilization    float64 `json:"utilization_pct"`
}

func perms(l *models.ShareLink) PortalPermissions {
	return PortalPermissions{Overview: l.CanViewOverview, Schedule: l.CanViewSchedule, Milestones: l.CanViewMilestones, Updates: l.CanViewUpdates,
		Documents: l.CanViewDocuments, Photos: l.CanViewPhotos, Reports: l.CanViewReports, Budget: l.CanViewBudget, Approve: l.CanApproveMilestones}
}

func publicDoc(d models.Document) PublicDocument {
	return PublicDocument{ID: d.ID, Title: d.Title, Description: d.Description, Category: d.Category, Filename: d.OriginalFilename,
		ContentType: d.ContentType, SizeBytes: d.SizeBytes, PublishedAt: d.PublishedAt, PreviewURL: d.PreviewURL}
}

func publicUpdate(u models.ProjectUpdate) PublicUpdate {
	return PublicUpdate{ID: u.ID, Title: u.Title, Summary: u.Summary, PeriodStart: u.PeriodStart, PeriodEnd: u.PeriodEnd, Progress: u.ProgressSnapshot,
		CompletedActivities: u.CompletedActivities, OngoingActivities: u.OngoingActivities, UpcomingActivities: u.UpcomingActivities,
		Challenges: u.Challenges, CorrectiveActions: u.CorrectiveActions, PublishedAt: u.PublishedAt, Photos: []PublicDocument{}}
}

func publicPhases(phases []models.Phase, progress map[uuid.UUID]float64) []PublicPhase {
	out := make([]PublicPhase, 0, len(phases))
	for _, p := range phases {
		if p.Status == "CANCELLED" {
			continue
		}
		out = append(out, PublicPhase{ID: p.ID, Name: p.Name, Sequence: p.Sequence, StartDate: p.StartDate, EndDate: p.EndDate, Status: p.Status, Progress: progress[p.ID]})
	}
	return out
}

// docAllowed applies per-link permissions to a document. Financial documents require budget visibility.
func docAllowed(l *models.ShareLink, d *models.Document) bool {
	if !d.ClientVisible || d.PublishedAt == nil {
		return false
	}
	if d.ExpenseID != nil || d.Category == "INVOICE" {
		return l.CanViewBudget && l.CanViewDocuments
	}
	if d.IsImage() {
		return l.CanViewPhotos || l.CanViewDocuments
	}
	return l.CanViewDocuments
}

func (s *PortalService) presignImages(ctx context.Context, docs []models.Document) {
	for i := range docs {
		if docs[i].IsImage() {
			if u, err := s.Store.PresignGet(ctx, docs[i].StorageKey, 15*time.Minute, docs[i].OriginalFilename, true); err == nil {
				docs[i].PreviewURL = u
			}
		}
	}
}

func (s *PortalService) publicMilestones(ctx context.Context, pc *PortalContext) ([]PublicMilestone, error) {
	ms, err := repository.ListMilestones(ctx, s.DB, pc.Link.ProjectID, true)
	if err != nil {
		return nil, err
	}
	visible := true
	docs, err := repository.ListDocuments(ctx, s.DB, repository.DocumentFilter{ProjectID: pc.Link.ProjectID, ClientVisible: &visible})
	if err != nil {
		return nil, err
	}
	s.presignImages(ctx, docs)
	out := make([]PublicMilestone, 0, len(ms))
	for _, m := range ms {
		pm := PublicMilestone{ID: m.ID, PhaseID: m.PhaseID, PhaseName: m.PhaseName, Title: m.Title, Description: m.Description, TargetDate: m.TargetDate,
			ActualCompletionDate: m.ActualCompletionDate, Status: m.Status, RequiresApproval: m.RequiresApproval, Deliverables: []PublicDocument{}}
		if m.ActualCompletionDate != nil {
			pm.CompletionNotes = m.CompletionNotes
		}
		if m.RequiresApproval {
			apps, err := repository.ListApprovals(ctx, s.DB, m.ID)
			if err != nil {
				return nil, err
			}
			for _, a := range apps {
				if a.Status == "SUPERSEDED" {
					continue
				}
				pm.Decision = &PublicDecision{Status: a.Status, DecidedAt: a.DecidedAt, DecidedBy: a.DecidedByName, Comments: a.Comments}
				break
			}
		}
		for i := range docs {
			if docs[i].MilestoneID != nil && *docs[i].MilestoneID == m.ID && docAllowed(&pc.Link, &docs[i]) {
				pm.Deliverables = append(pm.Deliverables, publicDoc(docs[i]))
			}
		}
		out = append(out, pm)
	}
	return out, nil
}

func (s *PortalService) Overview(ctx context.Context, pc *PortalContext) (*PublicOverview, error) {
	p, err := repository.ProjectByID(ctx, s.DB, pc.Link.ProjectID)
	if err != nil {
		return nil, err
	}
	company, err := s.settings.Public(ctx)
	if err != nil {
		return nil, err
	}
	ov := &PublicOverview{Company: company, Permissions: perms(&pc.Link), SessionExpires: pc.Link.ExpiresAt, ServerTime: s.now(),
		Project: PublicProject{Name: p.Name, Reference: p.Reference, ClientName: p.ClientName}}
	if !pc.Link.CanViewOverview {
		return ov, nil
	}
	pv, err := s.progress.View(ctx, s.DB, p)
	if err != nil {
		return nil, err
	}
	phases, err := repository.ListPhases(ctx, s.DB, p.ID)
	if err != nil {
		return nil, err
	}
	prog := map[uuid.UUID]float64{}
	for _, ph := range pv.Phases {
		prog[ph.ID] = ph.Progress
	}
	d := &PublicDetails{Description: p.Description, Location: p.Location, Status: p.Status, StartDate: p.StartDate, PlannedEndDate: p.PlannedEndDate,
		ForecastEndDate: pv.ForecastEndDate, ActualEndDate: p.ActualEndDate, Progress: pv.PublishedProgress, PlannedProgress: pv.PlannedProgress,
		ProgressUpdatedAt: p.ProgressCalculatedAt, Phases: publicPhases(phases, prog)}
	if d.Status == "ARCHIVED" {
		d.Status = "COMPLETED"
		if p.ActualEndDate == nil {
			d.Status = "CLOSED"
		}
	}
	ms, err := repository.ListMilestones(ctx, s.DB, p.ID, true)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		d.MilestonesTotal++
		switch m.Status {
		case models.MilestoneCompleted, models.MilestoneApproved:
			d.MilestonesDone++
		case models.MilestoneAwaitingApproval:
			d.AwaitingApproval++
		}
		if m.ActualCompletionDate == nil && d.NextMilestone == nil {
			d.NextMilestone = &PublicMilestone{ID: m.ID, Title: m.Title, TargetDate: m.TargetDate, Status: m.Status, Deliverables: []PublicDocument{}}
		}
	}
	if pc.Link.CanViewUpdates {
		ups, err := repository.ListUpdates(ctx, s.DB, p.ID, true)
		if err != nil {
			return nil, err
		}
		if len(ups) > 0 {
			u := publicUpdate(ups[0])
			d.LastUpdate = &u
		}
	}
	ov.Details = d
	return ov, nil
}

func (s *PortalService) Schedule(ctx context.Context, pc *PortalContext) (*PublicSchedule, error) {
	if !pc.Link.CanViewSchedule {
		return nil, errSectionOff
	}
	v, err := s.schedule.build(ctx, pc.Link.ProjectID, true)
	if err != nil {
		return nil, err
	}
	prog := map[uuid.UUID]float64{}
	for _, ph := range v.Phases {
		prog[ph.ID] = ph.Progress
	}
	out := &PublicSchedule{StartDate: v.StartDate, PlannedEndDate: v.PlannedEndDate, ForecastEnd: v.ForecastEnd, Today: v.Today,
		Phases: publicPhases(v.Phases, prog), Tasks: []PublicTask{}, Milestones: []PublicMilestone{}, Dependencies: []PublicDependency{}, Baseline: []PublicBaselineItem{}}
	for _, t := range v.Tasks {
		out.Tasks = append(out.Tasks, PublicTask{ID: t.ID, PhaseID: t.PhaseID, ParentTaskID: t.ParentTaskID, Title: t.Title, Status: t.Status,
			StartDate: t.StartDate, DueDate: t.DueDate, CompletionPct: t.CompletionPct, IsOverdue: t.IsOverdue})
	}
	if pc.Link.CanViewMilestones {
		for _, m := range v.Milestones {
			out.Milestones = append(out.Milestones, PublicMilestone{ID: m.ID, PhaseID: m.PhaseID, Title: m.Title, TargetDate: m.TargetDate,
				ActualCompletionDate: m.ActualCompletionDate, Status: m.Status, RequiresApproval: m.RequiresApproval, Deliverables: []PublicDocument{}})
		}
	}
	for _, d := range v.Dependencies {
		out.Dependencies = append(out.Dependencies, PublicDependency{PredecessorID: d.PredecessorID, SuccessorID: d.SuccessorID, Type: d.Type})
	}
	if v.Baseline != nil {
		for _, it := range v.Baseline.Items {
			if it.ItemType == "MILESTONE" && !pc.Link.CanViewMilestones {
				continue
			}
			out.Baseline = append(out.Baseline, PublicBaselineItem{ItemType: it.ItemType, ItemID: it.ItemID, StartDate: it.StartDate, EndDate: it.EndDate})
		}
	}
	return out, nil
}

func (s *PortalService) Milestones(ctx context.Context, pc *PortalContext) ([]PublicMilestone, error) {
	if !pc.Link.CanViewMilestones {
		return nil, errSectionOff
	}
	return s.publicMilestones(ctx, pc)
}

type DecisionInput struct {
	Decision string `json:"decision"` // APPROVED | REJECTED
	Name     string `json:"name"`
	Comments string `json:"comments"`
}

// Decide records the client's approval decision on a milestone awaiting approval.
func (s *PortalService) Decide(ctx context.Context, pc *PortalContext, milestoneID uuid.UUID, in DecisionInput) (*PublicMilestone, error) {
	if !pc.Link.CanViewMilestones || !pc.Link.CanApproveMilestones {
		return nil, httpx.NewError(http.StatusForbidden, "APPROVAL_NOT_PERMITTED", "This link cannot approve milestones")
	}
	v := httpx.NewValidator()
	v.OneOf("decision", in.Decision, models.MilestoneApproved, models.MilestoneRejected)
	in.Name = strings.TrimSpace(in.Name)
	in.Comments = strings.TrimSpace(in.Comments)
	v.Required("name", in.Name)
	v.MaxLen("name", in.Name, 200)
	v.MaxLen("comments", in.Comments, 5000)
	if in.Decision == models.MilestoneRejected {
		v.Check(len(in.Comments) >= 5, "comments", "please explain why the milestone is not accepted")
	}
	if err := v.Err(); err != nil {
		return nil, err
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		m, err := repository.MilestoneByID(ctx, tx, milestoneID)
		if err != nil || m.ProjectID != pc.Link.ProjectID || !m.ClientVisible {
			return httpx.NotFound("Milestone")
		}
		if m.Status != models.MilestoneAwaitingApproval {
			return httpx.Conflict("This milestone is not awaiting approval")
		}
		ap, err := repository.PendingApproval(ctx, tx, m.ID)
		if err != nil {
			return httpx.Conflict("No pending approval request")
		}
		if err := repository.DecideApproval(ctx, tx, ap.ID, in.Decision, in.Name, in.Comments, pc.Link.ID); err != nil {
			return err
		}
		before := m.Status
		m.Status = in.Decision
		if err := repository.UpdateMilestone(ctx, tx, m); err != nil {
			return err
		}
		linkID := pc.Link.ID
		if err := writeAudit(ctx, tx, auditEntry{ActorType: "CLIENT", ActorName: in.Name + " (client link)", Action: "milestone.client_" + strings.ToLower(in.Decision),
			EntityType: "milestone", EntityID: &m.ID, ProjectID: &m.ProjectID, Before: map[string]any{"status": before},
			After: map[string]any{"status": m.Status, "comments": in.Comments}, Metadata: map[string]any{"share_link_id": linkID}}); err != nil {
			return err
		}
		if err := repository.InsertAccessLog(ctx, tx, &linkID, &pc.SessionID, "MILESTONE_"+in.Decision, m.Title, pc.IP, truncate(pc.UA, 300)); err != nil {
			return err
		}
		return enqueue(ctx, tx, EvtMilestoneDecision, "milestone", &m.ID, &m.ProjectID, map[string]any{"title": m.Title, "decision": in.Decision, "by": in.Name, "comments": in.Comments})
	})
	if err != nil {
		return nil, err
	}
	all, err := s.publicMilestones(ctx, pc)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].ID == milestoneID {
			return &all[i], nil
		}
	}
	return nil, httpx.NotFound("Milestone")
}

func (s *PortalService) Updates(ctx context.Context, pc *PortalContext) ([]PublicUpdate, error) {
	if !pc.Link.CanViewUpdates {
		return nil, errSectionOff
	}
	ups, err := repository.ListUpdates(ctx, s.DB, pc.Link.ProjectID, true)
	if err != nil {
		return nil, err
	}
	var photos map[uuid.UUID]models.Document
	if pc.Link.CanViewPhotos {
		visible := true
		docs, err := repository.ListDocuments(ctx, s.DB, repository.DocumentFilter{ProjectID: pc.Link.ProjectID, ClientVisible: &visible, ImagesOnly: true})
		if err != nil {
			return nil, err
		}
		s.presignImages(ctx, docs)
		photos = map[uuid.UUID]models.Document{}
		for _, d := range docs {
			photos[d.ID] = d
		}
	}
	out := make([]PublicUpdate, 0, len(ups))
	for _, u := range ups {
		pu := publicUpdate(u)
		for _, id := range u.PhotoIDs {
			if d, ok := photos[id]; ok && docAllowed(&pc.Link, &d) {
				pu.Photos = append(pu.Photos, publicDoc(d))
			}
		}
		out = append(out, pu)
	}
	return out, nil
}

func (s *PortalService) Documents(ctx context.Context, pc *PortalContext) ([]PublicDocument, error) {
	if !pc.Link.CanViewDocuments {
		return nil, errSectionOff
	}
	visible := true
	docs, err := repository.ListDocuments(ctx, s.DB, repository.DocumentFilter{ProjectID: pc.Link.ProjectID, ClientVisible: &visible, ExcludeImages: true})
	if err != nil {
		return nil, err
	}
	out := []PublicDocument{}
	for i := range docs {
		if docAllowed(&pc.Link, &docs[i]) {
			out = append(out, publicDoc(docs[i]))
		}
	}
	return out, nil
}

func (s *PortalService) Photos(ctx context.Context, pc *PortalContext) ([]PublicDocument, error) {
	if !pc.Link.CanViewPhotos {
		return nil, errSectionOff
	}
	visible := true
	docs, err := repository.ListDocuments(ctx, s.DB, repository.DocumentFilter{ProjectID: pc.Link.ProjectID, ClientVisible: &visible, ImagesOnly: true, ExcludeExpenseDocs: true})
	if err != nil {
		return nil, err
	}
	s.presignImages(ctx, docs)
	out := []PublicDocument{}
	for i := range docs {
		if docAllowed(&pc.Link, &docs[i]) {
			out = append(out, publicDoc(docs[i]))
		}
	}
	return out, nil
}

func (s *PortalService) Reports(ctx context.Context, pc *PortalContext) ([]PublicReport, error) {
	if !pc.Link.CanViewReports {
		return nil, errSectionOff
	}
	pid := pc.Link.ProjectID
	rs, err := repository.ListReports(ctx, s.DB, &pid, true, nil, uuid.Nil)
	if err != nil {
		return nil, err
	}
	out := make([]PublicReport, 0, len(rs))
	for _, r := range rs {
		out = append(out, PublicReport{ID: r.ID, Title: r.Title, PeriodStart: r.PeriodStart, PeriodEnd: r.PeriodEnd, SizeBytes: r.SizeBytes, PublishedAt: r.PublishedAt})
	}
	return out, nil
}

func (s *PortalService) Budget(ctx context.Context, pc *PortalContext) (*PublicBudget, error) {
	if !pc.Link.CanViewBudget {
		return nil, errSectionOff
	}
	p, err := repository.ProjectByID(ctx, s.DB, pc.Link.ProjectID)
	if err != nil {
		return nil, err
	}
	t, err := repository.SumExpenses(ctx, s.DB, p.ID, p.Currency)
	if err != nil {
		return nil, err
	}
	b := &PublicBudget{Currency: p.Currency, ApprovedBudget: p.Budget, Spent: round2(t.Total), Remaining: round2(p.Budget - t.Total)}
	if p.Budget > 0 {
		b.Utilization = round2(100 * t.Total / p.Budget)
	}
	return b, nil
}

// DocumentURL issues a short-lived signed URL after checking link permissions.
func (s *PortalService) DocumentURL(ctx context.Context, pc *PortalContext, docID uuid.UUID, inline bool) (string, error) {
	d, err := repository.DocumentByID(ctx, s.DB, docID)
	if err != nil || d.ProjectID != pc.Link.ProjectID || !docAllowed(&pc.Link, d) {
		return "", httpx.NotFound("Document")
	}
	u, err := s.Store.PresignGet(ctx, d.StorageKey, 5*time.Minute, d.OriginalFilename, inline && d.IsImage() || inline && d.ContentType == "application/pdf")
	if err != nil {
		return "", err
	}
	linkID := pc.Link.ID
	s.log(ctx, &linkID, &pc.SessionID, "DOWNLOAD", "document:"+d.Title, pc.IP, pc.UA)
	return u, nil
}

func (s *PortalService) ReportURL(ctx context.Context, pc *PortalContext, reportID uuid.UUID) (string, error) {
	if !pc.Link.CanViewReports {
		return "", errSectionOff
	}
	r, err := repository.ReportByID(ctx, s.DB, reportID)
	if err != nil || r.ProjectID != pc.Link.ProjectID || !r.ClientVisible || r.PublishedAt == nil {
		return "", httpx.NotFound("Report")
	}
	u, err := s.Store.PresignGet(ctx, r.StorageKey, 5*time.Minute, safeFilename(r.Title)+".pdf", false)
	if err != nil {
		return "", err
	}
	linkID := pc.Link.ID
	s.log(ctx, &linkID, &pc.SessionID, "DOWNLOAD", "report:"+r.Title, pc.IP, pc.UA)
	return u, nil
}

func safeFilename(s string) string {
	b := strings.Builder{}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	if b.Len() == 0 {
		return "report"
	}
	return b.String()
}
