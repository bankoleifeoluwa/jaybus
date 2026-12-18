// API types mirroring backend/internal/models and service DTOs.

export type Role = "SUPER_ADMIN" | "PROJECT_MANAGER" | "STAFF";
export type ProjectStatus = "DRAFT" | "PLANNED" | "ACTIVE" | "ON_HOLD" | "DELAYED" | "COMPLETED" | "CANCELLED" | "ARCHIVED";
export type TaskStatus = "BACKLOG" | "TODO" | "IN_PROGRESS" | "BLOCKED" | "IN_REVIEW" | "COMPLETED" | "CANCELLED";
export type MilestoneStatus = "PENDING" | "IN_PROGRESS" | "COMPLETED" | "OVERDUE" | "AWAITING_APPROVAL" | "APPROVED" | "REJECTED";
export type DepType = "FS" | "SS" | "FF" | "SF";

export interface User {
  id: string;
  email: string;
  full_name: string;
  role: Role;
  job_title: string;
  phone: string;
  is_active: boolean;
  last_login_at: string | null;
  created_at: string;
}

export interface ClientContact {
  id?: string;
  name: string;
  role: string;
  email: string;
  phone: string;
  is_primary?: boolean;
}

export interface Client {
  id: string;
  name: string;
  contact_name: string;
  contact_email: string;
  contact_phone: string;
  contact_count: number;
  /** Contact persons (single-client reads only). Optional; the first is the primary contact. */
  contacts?: ClientContact[];
  address: string;
  notes: string;
  is_active: boolean;
  project_count: number;
  created_at: string;
}

export interface Project {
  id: string;
  reference: string;
  name: string;
  client_id: string;
  client_name: string;
  description: string;
  manager_id: string | null;
  manager_name: string | null;
  start_date: string;
  planned_end_date: string;
  actual_end_date: string | null;
  status: ProjectStatus;
  priority: "LOW" | "NORMAL" | "HIGH" | "CRITICAL";
  location: string;
  budget: number;
  currency: string;
  calculated_progress: number;
  progress_adjustment: number;
  published_progress: number;
  progress_calculated_at: string | null;
  archived_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface Permissions {
  manage: boolean;
  finance: boolean;
  archive: boolean;
}

export interface Member {
  user_id: string;
  full_name: string;
  email: string;
  role: Role;
  job_title: string;
  project_role: string;
}

export interface Phase {
  id: string;
  project_id: string;
  name: string;
  description: string;
  sequence: number;
  start_date: string | null;
  end_date: string | null;
  weight: number;
  status: string;
  progress: number;
}

export interface Task {
  id: string;
  project_id: string;
  phase_id: string;
  parent_task_id: string | null;
  title: string;
  description: string;
  assignee_id: string | null;
  assignee_name: string | null;
  priority: "LOW" | "NORMAL" | "HIGH" | "URGENT";
  status: TaskStatus;
  start_date: string;
  due_date: string;
  estimated_hours: number | null;
  actual_completion_date: string | null;
  completion_pct: number;
  weight: number;
  client_visible: boolean;
  project_name: string;
  phase_name: string;
  is_overdue: boolean;
  updated_at: string;
}

export interface Dependency {
  id: string;
  predecessor_id: string;
  successor_id: string;
  type: DepType;
  lag_days: number;
}

export interface TaskDetail extends Task {
  subtasks: Task[];
  predecessors: Dependency[];
  successors: Dependency[];
  can_manage: boolean;
  can_update: boolean;
}

export interface Comment {
  id: string;
  author_name: string;
  body: string;
  created_at: string;
}

export interface Milestone {
  id: string;
  project_id: string;
  phase_id: string | null;
  phase_name: string | null;
  title: string;
  description: string;
  target_date: string;
  actual_completion_date: string | null;
  status: MilestoneStatus;
  responsible_id: string | null;
  responsible_name: string | null;
  completion_notes: string;
  client_visible: boolean;
  requires_approval: boolean;
}

export interface Approval {
  id: string;
  status: string;
  requested_at: string;
  decided_at: string | null;
  decided_by_name: string | null;
  comments: string;
}

export interface BaselineItem {
  item_type: "PHASE" | "TASK" | "MILESTONE";
  item_id: string;
  parent_id: string | null;
  name: string;
  start_date: string | null;
  end_date: string | null;
}

export interface Baseline {
  id: string;
  version: number;
  is_current: boolean;
  start_date: string;
  planned_end_date: string;
  budget: number;
  currency: string;
  reason: string;
  approved_by_name: string;
  created_at: string;
  items?: BaselineItem[];
}

export interface PhaseProgress {
  id: string;
  name: string;
  weight: number;
  status: string;
  progress: number;
  included: boolean;
}

export interface ProgressView {
  calculated_progress: number;
  adjustment: number;
  adjustment_at: string | null;
  published_progress: number;
  calculated_at: string | null;
  planned_progress: number;
  planned_basis: "BASELINE" | "CURRENT_PLAN";
  schedule_variance: number;
  behind_schedule: boolean;
  planned_end_date: string;
  baseline_end_date: string | null;
  forecast_end_date: string;
  forecast_slip_days: number;
  phases: PhaseProgress[];
  excluded_tasks: number;
  rules: string;
}

export interface Adjustment {
  id: string;
  calculated_progress: number;
  adjustment: number;
  resulting_progress: number;
  reason: string;
  created_by_name: string;
  created_at: string;
  reversed_at: string | null;
  reversal_reason: string | null;
}

export interface ActivityLog {
  id: string;
  actor_type: "USER" | "CLIENT" | "SYSTEM";
  actor_name: string;
  action: string;
  entity_type: string;
  entity_id: string | null;
  project_id: string | null;
  before: Record<string, unknown> | null;
  after: Record<string, unknown> | null;
  metadata: Record<string, unknown> | null;
  created_at: string;
}

export interface BudgetSummary {
  currency: string;
  approved_budget: number;
  baseline_budget: number | null;
  spent: number;
  remaining: number;
  utilization_pct: number;
  by_category: Record<string, number>;
}

export interface Expense {
  id: string;
  category: string;
  description: string;
  amount: number;
  currency: string;
  transaction_date: string;
  recorded_by_name: string;
  voided_at: string | null;
  void_reason: string | null;
  document_count: number;
}

export interface ProjectOverview {
  project: Project;
  progress: ProgressView;
  task_counts: Record<string, number>;
  overdue_tasks: Task[];
  upcoming_milestones: Milestone[];
  milestone_counts: Record<string, number>;
  members: Member[];
  budget?: BudgetSummary;
  baseline: Baseline | null;
  recent_activity: ActivityLog[];
  permissions: Permissions;
}

export interface DocumentItem {
  id: string;
  project_id: string;
  phase_id: string | null;
  task_id: string | null;
  milestone_id: string | null;
  category: string;
  title: string;
  description: string;
  original_filename: string;
  content_type: string;
  size_bytes: number;
  client_visible: boolean;
  published_at: string | null;
  uploaded_by_name: string;
  created_at: string;
  preview_url?: string;
}

export interface ProjectUpdate {
  id: string;
  title: string;
  summary: string;
  period_start: string;
  period_end: string;
  progress_snapshot: number;
  completed_activities: string;
  ongoing_activities: string;
  upcoming_activities: string;
  challenges: string;
  corrective_actions: string;
  client_visible: boolean;
  status: "DRAFT" | "PUBLISHED";
  published_at: string | null;
  author_name: string;
  photo_ids: string[];
  photos?: DocumentItem[];
  created_at: string;
}

export interface Report {
  id: string;
  project_id: string;
  title: string;
  period_start: string;
  period_end: string;
  size_bytes: number;
  client_visible: boolean;
  published_at: string | null;
  generated_by_name: string;
  created_at: string;
}

export interface ShareLink {
  id: string;
  label: string;
  expires_at: string | null;
  can_view_overview: boolean;
  can_view_schedule: boolean;
  can_view_milestones: boolean;
  can_view_updates: boolean;
  can_view_documents: boolean;
  can_view_photos: boolean;
  can_view_reports: boolean;
  can_view_budget: boolean;
  can_approve_milestones: boolean;
  notify_email: string;
  notify_milestones: boolean;
  notify_progress: boolean;
  notify_delays: boolean;
  notify_reports: boolean;
  notify_documents: boolean;
  notify_updates: boolean;
  last_used_at: string | null;
  use_count: number;
  revoked_at: string | null;
  created_at: string;
  has_password: boolean;
  active: boolean;
}

export interface AccessLog {
  id: string;
  event: string;
  detail: string;
  ip: string;
  user_agent: string;
  created_at: string;
}

export interface Notification {
  id: string;
  type: string;
  title: string;
  body: string;
  project_id: string | null;
  read_at: string | null;
  created_at: string;
}

export interface Schedule {
  project_id: string;
  start_date: string;
  planned_end_date: string;
  forecast_end_date: string;
  today: string;
  phases: Phase[];
  tasks: Task[];
  milestones: Milestone[];
  dependencies: Dependency[];
  baseline: Baseline | null;
  can_edit: boolean;
}

export interface Settings {
  company_name: string;
  company_tagline: string;
  brand_color: string;
  portal_poll_seconds: number;
  email_enabled?: boolean;
  pm_can_create_projects: boolean;
  significant_progress_threshold: number;
  max_progress_adjustment: number;
}

export interface ProjectHealth {
  id: string;
  reference: string;
  name: string;
  client_name: string;
  manager_name: string | null;
  status: ProjectStatus;
  priority: string;
  progress: number;
  planned_progress: number;
  variance: number;
  planned_end_date: string;
  forecast_end_date: string;
  slip_days: number;
  behind_schedule: boolean;
  budget?: number;
  spent?: number;
  currency: string;
  overdue_tasks: number;
  awaiting_approval: number;
}

export interface Dashboard {
  kpis: {
    total: number;
    active: number;
    completed: number;
    delayed: number;
    on_hold: number;
    nearing_completion: number;
    awaiting_approval: number;
    behind_schedule: number;
    budget?: Record<string, number>;
    spent?: Record<string, number>;
  };
  show_financials: boolean;
  status_distribution: Record<string, number>;
  projects: ProjectHealth[];
  upcoming_deadlines: { kind: "TASK" | "MILESTONE"; id: string; title: string; project_id: string; project_name: string; date: string; status: string; assignee_name: string | null }[];
  overdue_tasks: Task[];
  recent_activity: ActivityLog[];
  workload: { manager_id: string; manager_name: string; active_projects: number; open_tasks: number; overdue_tasks: number; behind_projects: number }[];
  attention: { project_id: string; name: string; reference: string; reasons: string[]; severity: number }[];
  today: string;
}

export interface CalendarEvent {
  kind: "TASK" | "MILESTONE";
  id: string;
  title: string;
  project_id: string;
  project_name: string;
  start: string;
  end: string;
  status: string;
  overdue: boolean;
  mine: boolean;
}
