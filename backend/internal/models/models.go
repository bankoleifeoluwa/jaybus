// Package models defines domain types shared by repositories, services and handlers.
package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Roles
const (
	RoleSuperAdmin     = "SUPER_ADMIN"
	RoleProjectManager = "PROJECT_MANAGER"
	RoleStaff          = "STAFF"
)

var Roles = []string{RoleSuperAdmin, RoleProjectManager, RoleStaff}

// Project statuses / priorities
var ProjectStatuses = []string{"DRAFT", "PLANNED", "ACTIVE", "ON_HOLD", "DELAYED", "COMPLETED", "CANCELLED", "ARCHIVED"}
var ProjectPriorities = []string{"LOW", "NORMAL", "HIGH", "CRITICAL"}

// Phase statuses
var PhaseStatuses = []string{"NOT_STARTED", "IN_PROGRESS", "COMPLETED", "ON_HOLD", "CANCELLED"}

// Task statuses / priorities
const (
	TaskBacklog    = "BACKLOG"
	TaskTodo       = "TODO"
	TaskInProgress = "IN_PROGRESS"
	TaskBlocked    = "BLOCKED"
	TaskInReview   = "IN_REVIEW"
	TaskCompleted  = "COMPLETED"
	TaskCancelled  = "CANCELLED"
)

var TaskStatuses = []string{TaskBacklog, TaskTodo, TaskInProgress, TaskBlocked, TaskInReview, TaskCompleted, TaskCancelled}
var TaskPriorities = []string{"LOW", "NORMAL", "HIGH", "URGENT"}
var DependencyTypes = []string{"FS", "SS", "FF", "SF"}

// Milestone statuses
const (
	MilestonePending          = "PENDING"
	MilestoneInProgress       = "IN_PROGRESS"
	MilestoneCompleted        = "COMPLETED"
	MilestoneOverdue          = "OVERDUE"
	MilestoneAwaitingApproval = "AWAITING_APPROVAL"
	MilestoneApproved         = "APPROVED"
	MilestoneRejected         = "REJECTED"
)

var MilestoneStatuses = []string{MilestonePending, MilestoneInProgress, MilestoneCompleted, MilestoneOverdue, MilestoneAwaitingApproval, MilestoneApproved, MilestoneRejected}

var DocumentCategories = []string{"CONTRACT", "PROPOSAL", "TECHNICAL_DOCUMENT", "INVOICE", "REPORT", "DRAWING", "PHOTOGRAPH", "COMPLETION_CERTIFICATE", "OTHER"}
var ExpenseCategories = []string{"LABOUR", "MATERIALS", "EQUIPMENT", "SUBCONTRACTOR", "TRANSPORT", "PERMITS", "OVERHEAD", "OTHER"}

type User struct {
	ID           uuid.UUID  `db:"id" json:"id"`
	Email        string     `db:"email" json:"email"`
	FullName     string     `db:"full_name" json:"full_name"`
	PasswordHash string     `db:"password_hash" json:"-"`
	Role         string     `db:"role" json:"role"`
	JobTitle     string     `db:"job_title" json:"job_title"`
	Phone        string     `db:"phone" json:"phone"`
	IsActive     bool       `db:"is_active" json:"is_active"`
	LastLoginAt  *time.Time `db:"last_login_at" json:"last_login_at"`
	CreatedAt    time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time  `db:"updated_at" json:"updated_at"`
}

// UserRef is a minimal user projection for embedding.
type UserRef struct {
	ID       uuid.UUID `db:"id" json:"id"`
	FullName string    `db:"full_name" json:"full_name"`
	Email    string    `db:"email" json:"email"`
	Role     string    `db:"role" json:"role"`
}

type Client struct {
	ID           uuid.UUID  `db:"id" json:"id"`
	Name         string     `db:"name" json:"name"`
	ContactName  string     `db:"contact_name" json:"contact_name"`
	ContactEmail string     `db:"contact_email" json:"contact_email"`
	ContactPhone string     `db:"contact_phone" json:"contact_phone"`
	Address      string     `db:"address" json:"address"`
	Notes        string     `db:"notes" json:"notes"`
	IsActive     bool       `db:"is_active" json:"is_active"`
	CreatedBy    *uuid.UUID `db:"created_by" json:"created_by"`
	CreatedAt    time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time  `db:"updated_at" json:"updated_at"`
	ProjectCount int        `db:"project_count" json:"project_count"`
	ContactCount int        `db:"contact_count" json:"contact_count"`
	// Contacts is loaded for single-client reads; ContactName/Email/Phone above describe the primary contact.
	Contacts []ClientContact `db:"-" json:"contacts"`
}

// ClientContact is a contact person at a client. Position 0 / IsPrimary marks the primary contact.
type ClientContact struct {
	ID        uuid.UUID `db:"id" json:"id"`
	ClientID  uuid.UUID `db:"client_id" json:"-"`
	Name      string    `db:"name" json:"name"`
	Role      string    `db:"role" json:"role"`
	Email     string    `db:"email" json:"email"`
	Phone     string    `db:"phone" json:"phone"`
	IsPrimary bool      `db:"is_primary" json:"is_primary"`
	Position  int       `db:"position" json:"-"`
}

type Project struct {
	ID                   uuid.UUID  `db:"id" json:"id"`
	Reference            string     `db:"reference" json:"reference"`
	Name                 string     `db:"name" json:"name"`
	ClientID             uuid.UUID  `db:"client_id" json:"client_id"`
	ClientName           string     `db:"client_name" json:"client_name"`
	Description          string     `db:"description" json:"description"`
	ManagerID            *uuid.UUID `db:"manager_id" json:"manager_id"`
	ManagerName          *string    `db:"manager_name" json:"manager_name"`
	StartDate            Date       `db:"start_date" json:"start_date"`
	PlannedEndDate       Date       `db:"planned_end_date" json:"planned_end_date"`
	ActualEndDate        *Date      `db:"actual_end_date" json:"actual_end_date"`
	Status               string     `db:"status" json:"status"`
	Priority             string     `db:"priority" json:"priority"`
	Location             string     `db:"location" json:"location"`
	Budget               float64    `db:"budget" json:"budget"`
	Currency             string     `db:"currency" json:"currency"`
	CalculatedProgress   float64    `db:"calculated_progress" json:"calculated_progress"`
	ProgressCalculatedAt *time.Time `db:"progress_calculated_at" json:"progress_calculated_at"`
	ActiveAdjustment     float64    `db:"active_adjustment" json:"progress_adjustment"`
	ArchivedAt           *time.Time `db:"archived_at" json:"archived_at"`
	CreatedBy            *uuid.UUID `db:"created_by" json:"created_by"`
	UpdatedBy            *uuid.UUID `db:"updated_by" json:"updated_by"`
	CreatedAt            time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt            time.Time  `db:"updated_at" json:"updated_at"`
	// Computed in service layer
	PublishedProgress float64 `db:"-" json:"published_progress"`
}

type ProjectMember struct {
	ProjectID   uuid.UUID `db:"project_id" json:"project_id"`
	UserID      uuid.UUID `db:"user_id" json:"user_id"`
	FullName    string    `db:"full_name" json:"full_name"`
	Email       string    `db:"email" json:"email"`
	Role        string    `db:"role" json:"role"`
	JobTitle    string    `db:"job_title" json:"job_title"`
	ProjectRole string    `db:"project_role" json:"project_role"`
	AddedAt     time.Time `db:"added_at" json:"added_at"`
}

type Phase struct {
	ID          uuid.UUID `db:"id" json:"id"`
	ProjectID   uuid.UUID `db:"project_id" json:"project_id"`
	Name        string    `db:"name" json:"name"`
	Description string    `db:"description" json:"description"`
	Sequence    int       `db:"sequence" json:"sequence"`
	StartDate   *Date     `db:"start_date" json:"start_date"`
	EndDate     *Date     `db:"end_date" json:"end_date"`
	Weight      float64   `db:"weight" json:"weight"`
	Status      string    `db:"status" json:"status"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
	Progress    float64   `db:"-" json:"progress"`
}

type Task struct {
	ID                   uuid.UUID  `db:"id" json:"id"`
	ProjectID            uuid.UUID  `db:"project_id" json:"project_id"`
	PhaseID              uuid.UUID  `db:"phase_id" json:"phase_id"`
	ParentTaskID         *uuid.UUID `db:"parent_task_id" json:"parent_task_id"`
	Title                string     `db:"title" json:"title"`
	Description          string     `db:"description" json:"description"`
	AssigneeID           *uuid.UUID `db:"assignee_id" json:"assignee_id"`
	AssigneeName         *string    `db:"assignee_name" json:"assignee_name"`
	Priority             string     `db:"priority" json:"priority"`
	Status               string     `db:"status" json:"status"`
	StartDate            Date       `db:"start_date" json:"start_date"`
	DueDate              Date       `db:"due_date" json:"due_date"`
	EstimatedHours       *float64   `db:"estimated_hours" json:"estimated_hours"`
	ActualCompletionDate *Date      `db:"actual_completion_date" json:"actual_completion_date"`
	CompletionPct        int        `db:"completion_pct" json:"completion_pct"`
	Weight               float64    `db:"weight" json:"weight"`
	SortOrder            int        `db:"sort_order" json:"sort_order"`
	ClientVisible        bool       `db:"client_visible" json:"client_visible"`
	CreatedBy            *uuid.UUID `db:"created_by" json:"created_by"`
	UpdatedBy            *uuid.UUID `db:"updated_by" json:"updated_by"`
	CreatedAt            time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt            time.Time  `db:"updated_at" json:"updated_at"`
	ProjectName          string     `db:"project_name" json:"project_name"`
	PhaseName            string     `db:"phase_name" json:"phase_name"`
	// Computed
	IsOverdue bool `db:"-" json:"is_overdue"`
}

func (t *Task) Active() bool { return t.Status != TaskCompleted && t.Status != TaskCancelled }

type Dependency struct {
	ID            uuid.UUID `db:"id" json:"id"`
	ProjectID     uuid.UUID `db:"project_id" json:"project_id"`
	PredecessorID uuid.UUID `db:"predecessor_id" json:"predecessor_id"`
	SuccessorID   uuid.UUID `db:"successor_id" json:"successor_id"`
	Type          string    `db:"type" json:"type"`
	LagDays       int       `db:"lag_days" json:"lag_days"`
	CreatedAt     time.Time `db:"created_at" json:"created_at"`
}

type TaskComment struct {
	ID         uuid.UUID `db:"id" json:"id"`
	TaskID     uuid.UUID `db:"task_id" json:"task_id"`
	AuthorID   uuid.UUID `db:"author_id" json:"author_id"`
	AuthorName string    `db:"author_name" json:"author_name"`
	Body       string    `db:"body" json:"body"`
	CreatedAt  time.Time `db:"created_at" json:"created_at"`
}

type Milestone struct {
	ID                   uuid.UUID  `db:"id" json:"id"`
	ProjectID            uuid.UUID  `db:"project_id" json:"project_id"`
	PhaseID              *uuid.UUID `db:"phase_id" json:"phase_id"`
	Title                string     `db:"title" json:"title"`
	Description          string     `db:"description" json:"description"`
	TargetDate           Date       `db:"target_date" json:"target_date"`
	ActualCompletionDate *Date      `db:"actual_completion_date" json:"actual_completion_date"`
	Status               string     `db:"status" json:"status"`
	ResponsibleID        *uuid.UUID `db:"responsible_id" json:"responsible_id"`
	ResponsibleName      *string    `db:"responsible_name" json:"responsible_name"`
	CompletionNotes      string     `db:"completion_notes" json:"completion_notes"`
	ClientVisible        bool       `db:"client_visible" json:"client_visible"`
	RequiresApproval     bool       `db:"requires_approval" json:"requires_approval"`
	CreatedBy            *uuid.UUID `db:"created_by" json:"created_by"`
	CreatedAt            time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt            time.Time  `db:"updated_at" json:"updated_at"`
	PhaseName            *string    `db:"phase_name" json:"phase_name"`
}

type Approval struct {
	ID            uuid.UUID  `db:"id" json:"id"`
	ProjectID     uuid.UUID  `db:"project_id" json:"project_id"`
	MilestoneID   uuid.UUID  `db:"milestone_id" json:"milestone_id"`
	Status        string     `db:"status" json:"status"`
	RequestedBy   *uuid.UUID `db:"requested_by" json:"requested_by"`
	RequestedAt   time.Time  `db:"requested_at" json:"requested_at"`
	DecidedAt     *time.Time `db:"decided_at" json:"decided_at"`
	DecidedByName *string    `db:"decided_by_name" json:"decided_by_name"`
	Comments      string     `db:"comments" json:"comments"`
}

type Baseline struct {
	ID             uuid.UUID      `db:"id" json:"id"`
	ProjectID      uuid.UUID      `db:"project_id" json:"project_id"`
	Version        int            `db:"version" json:"version"`
	IsCurrent      bool           `db:"is_current" json:"is_current"`
	StartDate      Date           `db:"start_date" json:"start_date"`
	PlannedEndDate Date           `db:"planned_end_date" json:"planned_end_date"`
	Budget         float64        `db:"budget" json:"budget"`
	Currency       string         `db:"currency" json:"currency"`
	Reason         string         `db:"reason" json:"reason"`
	ApprovedBy     uuid.UUID      `db:"approved_by" json:"approved_by"`
	ApprovedByName string         `db:"approved_by_name" json:"approved_by_name"`
	CreatedAt      time.Time      `db:"created_at" json:"created_at"`
	Items          []BaselineItem `db:"-" json:"items,omitempty"`
}

type BaselineItem struct {
	BaselineID uuid.UUID  `db:"baseline_id" json:"-"`
	ItemType   string     `db:"item_type" json:"item_type"`
	ItemID     uuid.UUID  `db:"item_id" json:"item_id"`
	ParentID   *uuid.UUID `db:"parent_id" json:"parent_id"`
	Name       string     `db:"name" json:"name"`
	StartDate  *Date      `db:"start_date" json:"start_date"`
	EndDate    *Date      `db:"end_date" json:"end_date"`
	Weight     *float64   `db:"weight" json:"weight"`
}

type ProgressAdjustment struct {
	ID                 uuid.UUID  `db:"id" json:"id"`
	ProjectID          uuid.UUID  `db:"project_id" json:"project_id"`
	CalculatedProgress float64    `db:"calculated_progress" json:"calculated_progress"`
	Adjustment         float64    `db:"adjustment" json:"adjustment"`
	ResultingProgress  float64    `db:"resulting_progress" json:"resulting_progress"`
	Reason             string     `db:"reason" json:"reason"`
	CreatedBy          uuid.UUID  `db:"created_by" json:"created_by"`
	CreatedByName      string     `db:"created_by_name" json:"created_by_name"`
	CreatedAt          time.Time  `db:"created_at" json:"created_at"`
	ReversedAt         *time.Time `db:"reversed_at" json:"reversed_at"`
	ReversedBy         *uuid.UUID `db:"reversed_by" json:"reversed_by"`
	ReversalReason     *string    `db:"reversal_reason" json:"reversal_reason"`
}

type Document struct {
	ID               uuid.UUID  `db:"id" json:"id"`
	ProjectID        uuid.UUID  `db:"project_id" json:"project_id"`
	PhaseID          *uuid.UUID `db:"phase_id" json:"phase_id"`
	TaskID           *uuid.UUID `db:"task_id" json:"task_id"`
	MilestoneID      *uuid.UUID `db:"milestone_id" json:"milestone_id"`
	ExpenseID        *uuid.UUID `db:"expense_id" json:"expense_id"`
	Category         string     `db:"category" json:"category"`
	Title            string     `db:"title" json:"title"`
	Description      string     `db:"description" json:"description"`
	OriginalFilename string     `db:"original_filename" json:"original_filename"`
	ContentType      string     `db:"content_type" json:"content_type"`
	SizeBytes        int64      `db:"size_bytes" json:"size_bytes"`
	StorageKey       string     `db:"storage_key" json:"-"`
	ChecksumSHA256   string     `db:"checksum_sha256" json:"checksum_sha256"`
	ClientVisible    bool       `db:"client_visible" json:"client_visible"`
	PublishedAt      *time.Time `db:"published_at" json:"published_at"`
	UploadedBy       uuid.UUID  `db:"uploaded_by" json:"uploaded_by"`
	UploadedByName   string     `db:"uploaded_by_name" json:"uploaded_by_name"`
	CreatedAt        time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt        time.Time  `db:"updated_at" json:"updated_at"`
	PreviewURL       string     `db:"-" json:"preview_url,omitempty"`
}

func (d *Document) IsImage() bool {
	switch d.ContentType {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return true
	}
	return false
}

type ProjectUpdate struct {
	ID                  uuid.UUID   `db:"id" json:"id"`
	ProjectID           uuid.UUID   `db:"project_id" json:"project_id"`
	Title               string      `db:"title" json:"title"`
	Summary             string      `db:"summary" json:"summary"`
	PeriodStart         Date        `db:"period_start" json:"period_start"`
	PeriodEnd           Date        `db:"period_end" json:"period_end"`
	ProgressSnapshot    float64     `db:"progress_snapshot" json:"progress_snapshot"`
	CompletedActivities string      `db:"completed_activities" json:"completed_activities"`
	OngoingActivities   string      `db:"ongoing_activities" json:"ongoing_activities"`
	UpcomingActivities  string      `db:"upcoming_activities" json:"upcoming_activities"`
	Challenges          string      `db:"challenges" json:"challenges"`
	CorrectiveActions   string      `db:"corrective_actions" json:"corrective_actions"`
	ClientVisible       bool        `db:"client_visible" json:"client_visible"`
	Status              string      `db:"status" json:"status"`
	PublishedAt         *time.Time  `db:"published_at" json:"published_at"`
	AuthorID            uuid.UUID   `db:"author_id" json:"author_id"`
	AuthorName          string      `db:"author_name" json:"author_name"`
	CreatedAt           time.Time   `db:"created_at" json:"created_at"`
	UpdatedAt           time.Time   `db:"updated_at" json:"updated_at"`
	PhotoIDs            []uuid.UUID `db:"photo_ids" json:"photo_ids"`
	Photos              []Document  `db:"-" json:"photos,omitempty"`
}

type Report struct {
	ID              uuid.UUID  `db:"id" json:"id"`
	ProjectID       uuid.UUID  `db:"project_id" json:"project_id"`
	Title           string     `db:"title" json:"title"`
	PeriodStart     Date       `db:"period_start" json:"period_start"`
	PeriodEnd       Date       `db:"period_end" json:"period_end"`
	StorageKey      string     `db:"storage_key" json:"-"`
	SizeBytes       int64      `db:"size_bytes" json:"size_bytes"`
	ClientVisible   bool       `db:"client_visible" json:"client_visible"`
	PublishedAt     *time.Time `db:"published_at" json:"published_at"`
	GeneratedBy     uuid.UUID  `db:"generated_by" json:"generated_by"`
	GeneratedByName string     `db:"generated_by_name" json:"generated_by_name"`
	CreatedAt       time.Time  `db:"created_at" json:"created_at"`
}

type Expense struct {
	ID              uuid.UUID  `db:"id" json:"id"`
	ProjectID       uuid.UUID  `db:"project_id" json:"project_id"`
	Category        string     `db:"category" json:"category"`
	Description     string     `db:"description" json:"description"`
	Amount          float64    `db:"amount" json:"amount"`
	Currency        string     `db:"currency" json:"currency"`
	TransactionDate Date       `db:"transaction_date" json:"transaction_date"`
	RecordedBy      uuid.UUID  `db:"recorded_by" json:"recorded_by"`
	RecordedByName  string     `db:"recorded_by_name" json:"recorded_by_name"`
	CreatedAt       time.Time  `db:"created_at" json:"created_at"`
	VoidedAt        *time.Time `db:"voided_at" json:"voided_at"`
	VoidReason      *string    `db:"void_reason" json:"void_reason"`
	DocumentCount   int        `db:"document_count" json:"document_count"`
}

type ShareLink struct {
	ID                   uuid.UUID  `db:"id" json:"id"`
	ProjectID            uuid.UUID  `db:"project_id" json:"project_id"`
	TokenHash            []byte     `db:"token_hash" json:"-"`
	Label                string     `db:"label" json:"label"`
	PasswordHash         *string    `db:"password_hash" json:"-"`
	ExpiresAt            *time.Time `db:"expires_at" json:"expires_at"`
	CanViewOverview      bool       `db:"can_view_overview" json:"can_view_overview"`
	CanViewSchedule      bool       `db:"can_view_schedule" json:"can_view_schedule"`
	CanViewMilestones    bool       `db:"can_view_milestones" json:"can_view_milestones"`
	CanViewUpdates       bool       `db:"can_view_updates" json:"can_view_updates"`
	CanViewDocuments     bool       `db:"can_view_documents" json:"can_view_documents"`
	CanViewPhotos        bool       `db:"can_view_photos" json:"can_view_photos"`
	CanViewReports       bool       `db:"can_view_reports" json:"can_view_reports"`
	CanViewBudget        bool       `db:"can_view_budget" json:"can_view_budget"`
	CanApproveMilestones bool       `db:"can_approve_milestones" json:"can_approve_milestones"`
	NotifyEmail          string     `db:"notify_email" json:"notify_email"`
	NotifyMilestones     bool       `db:"notify_milestones" json:"notify_milestones"`
	NotifyProgress       bool       `db:"notify_progress" json:"notify_progress"`
	NotifyDelays         bool       `db:"notify_delays" json:"notify_delays"`
	NotifyReports        bool       `db:"notify_reports" json:"notify_reports"`
	NotifyDocuments      bool       `db:"notify_documents" json:"notify_documents"`
	NotifyUpdates        bool       `db:"notify_updates" json:"notify_updates"`
	LastUsedAt           *time.Time `db:"last_used_at" json:"last_used_at"`
	UseCount             int        `db:"use_count" json:"use_count"`
	RevokedAt            *time.Time `db:"revoked_at" json:"revoked_at"`
	CreatedBy            uuid.UUID  `db:"created_by" json:"created_by"`
	CreatedAt            time.Time  `db:"created_at" json:"created_at"`
	UpdatedAt            time.Time  `db:"updated_at" json:"updated_at"`
	HasPassword          bool       `db:"-" json:"has_password"`
	Active               bool       `db:"-" json:"active"`
}

type AccessLog struct {
	ID        uuid.UUID  `db:"id" json:"id"`
	LinkID    *uuid.UUID `db:"link_id" json:"link_id"`
	Event     string     `db:"event" json:"event"`
	Detail    string     `db:"detail" json:"detail"`
	IP        string     `db:"ip" json:"ip"`
	UserAgent string     `db:"user_agent" json:"user_agent"`
	CreatedAt time.Time  `db:"created_at" json:"created_at"`
}

type ActivityLog struct {
	ID         uuid.UUID       `db:"id" json:"id"`
	ActorType  string          `db:"actor_type" json:"actor_type"`
	ActorID    *uuid.UUID      `db:"actor_id" json:"actor_id"`
	ActorName  string          `db:"actor_name" json:"actor_name"`
	Action     string          `db:"action" json:"action"`
	EntityType string          `db:"entity_type" json:"entity_type"`
	EntityID   *uuid.UUID      `db:"entity_id" json:"entity_id"`
	ProjectID  *uuid.UUID      `db:"project_id" json:"project_id"`
	Before     json.RawMessage `db:"before_data" json:"before"`
	After      json.RawMessage `db:"after_data" json:"after"`
	Metadata   json.RawMessage `db:"metadata" json:"metadata"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`
}

type Notification struct {
	ID         uuid.UUID  `db:"id" json:"id"`
	UserID     uuid.UUID  `db:"user_id" json:"user_id"`
	Type       string     `db:"type" json:"type"`
	Title      string     `db:"title" json:"title"`
	Body       string     `db:"body" json:"body"`
	ProjectID  *uuid.UUID `db:"project_id" json:"project_id"`
	EntityType string     `db:"entity_type" json:"entity_type"`
	EntityID   *uuid.UUID `db:"entity_id" json:"entity_id"`
	ReadAt     *time.Time `db:"read_at" json:"read_at"`
	CreatedAt  time.Time  `db:"created_at" json:"created_at"`
}

type OutboxEvent struct {
	ID            uuid.UUID       `db:"id"`
	EventType     string          `db:"event_type"`
	AggregateType string          `db:"aggregate_type"`
	AggregateID   *uuid.UUID      `db:"aggregate_id"`
	ProjectID     *uuid.UUID      `db:"project_id"`
	Payload       json.RawMessage `db:"payload"`
	Attempts      int             `db:"attempts"`
	CreatedAt     time.Time       `db:"created_at"`
}

// Actor identifies who performs an operation.
type Actor struct {
	ID   uuid.UUID
	Name string
	Role string
}

func (a Actor) IsAdmin() bool { return a.Role == RoleSuperAdmin }
