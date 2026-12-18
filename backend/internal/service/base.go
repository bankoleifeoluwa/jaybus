// Package service contains the business logic. Services own transactions; every state change writes its
// audit record and outbox event in the same transaction as the domain change.
package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/company/projectsystem/internal/config"
	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/security"
	"github.com/company/projectsystem/internal/storage"
)

// Deps are shared by every service.
type Deps struct {
	DB     *pgxpool.Pool
	Cfg    *config.Config
	Store  storage.ObjectStore
	Log    *slog.Logger
	Hasher *security.Hasher
	Clock  func() time.Time
}

func (d *Deps) now() time.Time      { return d.Clock().UTC() }
func (d *Deps) today() models.Date  { return models.DateOf(d.now()) }
func (d *Deps) tx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return database.WithTx(ctx, d.DB, fn)
}

// Services aggregates all domain services.
type Services struct {
	Deps          *Deps
	Auth          *AuthService
	Users         *UserService
	Clients       *ClientService
	Projects      *ProjectService
	Phases        *PhaseService
	Tasks         *TaskService
	Schedule      *ScheduleService
	Progress      *ProgressService
	Baselines     *BaselineService
	Milestones    *MilestoneService
	Sharing       *SharingService
	Portal        *PortalService
	Documents     *DocumentService
	Updates       *UpdateService
	Reports       *ReportService
	Expenses      *ExpenseService
	Dashboard     *DashboardService
	Notifications *NotificationService
	Settings      *SettingsService
	Audit         *AuditService
}

func New(d *Deps) *Services {
	if d.Clock == nil {
		d.Clock = time.Now
	}
	s := &Services{Deps: d}
	s.Settings = &SettingsService{d}
	s.Audit = &AuditService{d}
	s.Progress = &ProgressService{Deps: d, settings: s.Settings}
	s.Auth = &AuthService{d}
	s.Users = &UserService{d}
	s.Clients = &ClientService{d}
	s.Projects = &ProjectService{Deps: d, progress: s.Progress, settings: s.Settings}
	s.Phases = &PhaseService{Deps: d, progress: s.Progress}
	s.Schedule = &ScheduleService{Deps: d}
	s.Tasks = &TaskService{Deps: d, progress: s.Progress, schedule: s.Schedule}
	s.Phases.tasks = s.Tasks
	s.Baselines = &BaselineService{d}
	s.Milestones = &MilestoneService{d}
	s.Sharing = &SharingService{d}
	s.Documents = &DocumentService{d}
	s.Updates = &UpdateService{Deps: d, progress: s.Progress}
	s.Reports = &ReportService{Deps: d, progress: s.Progress, settings: s.Settings}
	s.Expenses = &ExpenseService{d}
	s.Portal = &PortalService{Deps: d, progress: s.Progress, settings: s.Settings, schedule: s.Schedule, milestones: s.Milestones}
	s.Dashboard = &DashboardService{Deps: d, progress: s.Progress}
	s.Notifications = &NotificationService{d}
	return s
}

// ---------------------------------------------------------------------------
// Audit trail
// ---------------------------------------------------------------------------

type auditEntry struct {
	Actor      *models.Actor // nil → SYSTEM
	ActorType  string        // override (CLIENT)
	ActorName  string
	Action     string
	EntityType string
	EntityID   *uuid.UUID
	ProjectID  *uuid.UUID
	Before     any
	After      any
	Metadata   any
}

func jsonOrNil(v any) []byte {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return nil
	}
	return b
}

func writeAudit(ctx context.Context, q database.DBTX, e auditEntry) error {
	actorType, name := "SYSTEM", e.ActorName
	var actorID *uuid.UUID
	if e.Actor != nil {
		actorType = "USER"
		id := e.Actor.ID
		actorID = &id
		if name == "" {
			name = e.Actor.Name
		}
	}
	if e.ActorType != "" {
		actorType = e.ActorType
	}
	_, err := q.Exec(ctx, `INSERT INTO activity_logs (actor_type, actor_id, actor_name, action, entity_type, entity_id, project_id, before_data, after_data, metadata)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		actorType, actorID, name, e.Action, e.EntityType, e.EntityID, e.ProjectID, jsonOrNil(e.Before), jsonOrNil(e.After), jsonOrNil(e.Metadata))
	return err
}

// ---------------------------------------------------------------------------
// Transactional outbox
// ---------------------------------------------------------------------------

// Domain event types
const (
	EvtTaskAssigned              = "TaskAssigned"
	EvtTaskCompleted             = "TaskCompleted"
	EvtTaskProgressChanged       = "TaskProgressChanged"
	EvtMilestoneCompleted        = "MilestoneCompleted"
	EvtMilestoneAwaitingApproval = "MilestoneAwaitingApproval"
	EvtMilestoneDecision         = "MilestoneApprovalDecided"
	EvtMilestoneOverdue          = "MilestoneOverdue"
	EvtProgressRecalculated      = "ProjectProgressRecalculated"
	EvtScheduleChanged           = "ProjectScheduleChanged"
	EvtProjectDelayed            = "ProjectDelayed"
	EvtDocumentPublished         = "ClientDocumentPublished"
	EvtUpdatePublished           = "ProjectUpdatePublished"
	EvtReportPublished           = "ReportPublished"
	EvtProjectManagerAssigned    = "ProjectManagerAssigned"
)

func enqueue(ctx context.Context, q database.DBTX, eventType, aggType string, aggID *uuid.UUID, projectID *uuid.UUID, payload any) error {
	b := jsonOrNil(payload)
	if b == nil {
		b = []byte("{}")
	}
	_, err := q.Exec(ctx, `INSERT INTO outbox_events (event_type, aggregate_type, aggregate_id, project_id, payload) VALUES ($1,$2,$3,$4,$5)`,
		eventType, aggType, aggID, projectID, b)
	return err
}

func ptr[T any](v T) *T { return &v }

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }
