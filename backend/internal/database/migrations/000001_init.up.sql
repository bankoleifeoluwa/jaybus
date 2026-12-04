-- Project Execution, Monitoring & Client Reporting System
-- Initial schema. All timestamps are timestamptz (stored in UTC). All primary keys are UUIDs.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- ---------------------------------------------------------------------------
-- Employees and authentication
-- ---------------------------------------------------------------------------
CREATE TABLE users (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email           text NOT NULL,
    full_name       text NOT NULL,
    password_hash   text NOT NULL,
    role            text NOT NULL CHECK (role IN ('SUPER_ADMIN','PROJECT_MANAGER','STAFF')),
    job_title       text NOT NULL DEFAULT '',
    phone           text NOT NULL DEFAULT '',
    is_active       boolean NOT NULL DEFAULT true,
    last_login_at   timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_lower_uq ON users (lower(email));

CREATE TABLE employee_sessions (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash    bytea NOT NULL UNIQUE,
    expires_at    timestamptz NOT NULL,
    absolute_expires_at timestamptz NOT NULL,
    last_seen_at  timestamptz NOT NULL DEFAULT now(),
    ip            text NOT NULL DEFAULT '',
    user_agent    text NOT NULL DEFAULT '',
    revoked_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX employee_sessions_user_idx ON employee_sessions (user_id);

-- ---------------------------------------------------------------------------
-- Clients and projects
-- ---------------------------------------------------------------------------
CREATE TABLE clients (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name           text NOT NULL,
    contact_name   text NOT NULL DEFAULT '',
    contact_email  text NOT NULL DEFAULT '',
    contact_phone  text NOT NULL DEFAULT '',
    address        text NOT NULL DEFAULT '',
    notes          text NOT NULL DEFAULT '',
    is_active      boolean NOT NULL DEFAULT true,
    created_by     uuid REFERENCES users(id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX clients_name_lower_uq ON clients (lower(name));

CREATE TABLE projects (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    reference               text NOT NULL UNIQUE,
    name                    text NOT NULL,
    client_id               uuid NOT NULL REFERENCES clients(id),
    description             text NOT NULL DEFAULT '',
    manager_id              uuid REFERENCES users(id),
    start_date              date NOT NULL,
    planned_end_date        date NOT NULL,
    actual_end_date         date,
    status                  text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','PLANNED','ACTIVE','ON_HOLD','DELAYED','COMPLETED','CANCELLED','ARCHIVED')),
    priority                text NOT NULL DEFAULT 'NORMAL' CHECK (priority IN ('LOW','NORMAL','HIGH','CRITICAL')),
    location                text NOT NULL DEFAULT '',
    budget                  numeric(18,2) NOT NULL DEFAULT 0 CHECK (budget >= 0),
    currency                char(3) NOT NULL DEFAULT 'USD',
    -- Derived cache. Authoritative inputs are tasks/phases/progress_adjustments.
    -- Rebuilt by the progress engine inside the same transaction as every input change.
    calculated_progress     numeric(5,2) NOT NULL DEFAULT 0 CHECK (calculated_progress BETWEEN 0 AND 100),
    progress_calculated_at  timestamptz,
    last_notified_progress  numeric(5,2) NOT NULL DEFAULT 0,
    status_before_archive   text,
    archived_at             timestamptz,
    created_by              uuid REFERENCES users(id),
    updated_by              uuid REFERENCES users(id),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK (planned_end_date >= start_date)
);
CREATE INDEX projects_client_idx ON projects (client_id);
CREATE INDEX projects_manager_idx ON projects (manager_id);
CREATE INDEX projects_status_idx ON projects (status);

CREATE TABLE project_members (
    project_id   uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users(id),
    project_role text NOT NULL DEFAULT '',
    added_by     uuid REFERENCES users(id),
    added_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, user_id)
);
CREATE INDEX project_members_user_idx ON project_members (user_id);

-- ---------------------------------------------------------------------------
-- Execution: phases, tasks, dependencies, comments, milestones
-- ---------------------------------------------------------------------------
CREATE TABLE project_phases (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        text NOT NULL,
    description text NOT NULL DEFAULT '',
    sequence    int NOT NULL DEFAULT 0,
    start_date  date,
    end_date    date,
    weight      numeric(8,2) NOT NULL DEFAULT 1 CHECK (weight >= 0),
    status      text NOT NULL DEFAULT 'NOT_STARTED' CHECK (status IN ('NOT_STARTED','IN_PROGRESS','COMPLETED','ON_HOLD','CANCELLED')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (end_date IS NULL OR start_date IS NULL OR end_date >= start_date)
);
CREATE INDEX project_phases_project_idx ON project_phases (project_id, sequence);

CREATE TABLE tasks (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id              uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    phase_id                uuid NOT NULL REFERENCES project_phases(id),
    parent_task_id          uuid REFERENCES tasks(id),
    title                   text NOT NULL,
    description             text NOT NULL DEFAULT '',
    assignee_id             uuid REFERENCES users(id),
    priority                text NOT NULL DEFAULT 'NORMAL' CHECK (priority IN ('LOW','NORMAL','HIGH','URGENT')),
    status                  text NOT NULL DEFAULT 'TODO' CHECK (status IN ('BACKLOG','TODO','IN_PROGRESS','BLOCKED','IN_REVIEW','COMPLETED','CANCELLED')),
    start_date              date NOT NULL,
    due_date                date NOT NULL,
    estimated_hours         numeric(10,2),
    actual_completion_date  date,
    completion_pct          int NOT NULL DEFAULT 0 CHECK (completion_pct BETWEEN 0 AND 100),
    weight                  numeric(8,2) NOT NULL DEFAULT 1 CHECK (weight > 0),
    sort_order              int NOT NULL DEFAULT 0,
    client_visible          boolean NOT NULL DEFAULT true,
    created_by              uuid REFERENCES users(id),
    updated_by              uuid REFERENCES users(id),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CHECK (due_date >= start_date),
    CHECK (parent_task_id IS NULL OR parent_task_id <> id)
);
CREATE INDEX tasks_project_idx ON tasks (project_id);
CREATE INDEX tasks_phase_idx ON tasks (phase_id);
CREATE INDEX tasks_parent_idx ON tasks (parent_task_id);
CREATE INDEX tasks_assignee_idx ON tasks (assignee_id);

CREATE TABLE task_dependencies (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id      uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    predecessor_id  uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    successor_id    uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    type            text NOT NULL DEFAULT 'FS' CHECK (type IN ('FS','SS','FF','SF')),
    lag_days        int NOT NULL DEFAULT 0,
    created_by      uuid REFERENCES users(id),
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (predecessor_id, successor_id),
    CHECK (predecessor_id <> successor_id)
);
CREATE INDEX task_dependencies_project_idx ON task_dependencies (project_id);

CREATE TABLE task_comments (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id     uuid NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    author_id   uuid NOT NULL REFERENCES users(id),
    body        text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX task_comments_task_idx ON task_comments (task_id, created_at);

CREATE TABLE milestones (
    id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id              uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    phase_id                uuid REFERENCES project_phases(id) ON DELETE SET NULL,
    title                   text NOT NULL,
    description             text NOT NULL DEFAULT '',
    target_date             date NOT NULL,
    actual_completion_date  date,
    status                  text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','IN_PROGRESS','COMPLETED','OVERDUE','AWAITING_APPROVAL','APPROVED','REJECTED')),
    responsible_id          uuid REFERENCES users(id),
    completion_notes        text NOT NULL DEFAULT '',
    client_visible          boolean NOT NULL DEFAULT true,
    requires_approval       boolean NOT NULL DEFAULT false,
    created_by              uuid REFERENCES users(id),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX milestones_project_idx ON milestones (project_id, target_date);

-- ---------------------------------------------------------------------------
-- Baselines and progress
-- ---------------------------------------------------------------------------
CREATE TABLE project_baselines (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id        uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    version           int NOT NULL,
    is_current        boolean NOT NULL DEFAULT true,
    start_date        date NOT NULL,
    planned_end_date  date NOT NULL,
    budget            numeric(18,2) NOT NULL,
    currency          char(3) NOT NULL,
    reason            text NOT NULL DEFAULT '',
    approved_by       uuid NOT NULL REFERENCES users(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (project_id, version)
);
CREATE UNIQUE INDEX project_baselines_current_uq ON project_baselines (project_id) WHERE is_current;

CREATE TABLE baseline_items (
    baseline_id  uuid NOT NULL REFERENCES project_baselines(id) ON DELETE CASCADE,
    item_type    text NOT NULL CHECK (item_type IN ('PHASE','TASK','MILESTONE')),
    item_id      uuid NOT NULL,
    parent_id    uuid,
    name         text NOT NULL,
    start_date   date,
    end_date     date,
    weight       numeric(8,2),
    PRIMARY KEY (baseline_id, item_type, item_id)
);

CREATE TABLE progress_adjustments (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id           uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    calculated_progress  numeric(5,2) NOT NULL,
    adjustment           numeric(5,2) NOT NULL CHECK (adjustment BETWEEN -100 AND 100),
    resulting_progress   numeric(5,2) NOT NULL,
    reason               text NOT NULL CHECK (length(trim(reason)) >= 10),
    created_by           uuid NOT NULL REFERENCES users(id),
    created_at           timestamptz NOT NULL DEFAULT now(),
    reversed_at          timestamptz,
    reversed_by          uuid REFERENCES users(id),
    reversal_reason      text
);
CREATE INDEX progress_adjustments_project_idx ON progress_adjustments (project_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- Documents, updates, reports, expenses
-- ---------------------------------------------------------------------------
CREATE TABLE project_expenses (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id        uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    category          text NOT NULL CHECK (category IN ('LABOUR','MATERIALS','EQUIPMENT','SUBCONTRACTOR','TRANSPORT','PERMITS','OVERHEAD','OTHER')),
    description       text NOT NULL,
    amount            numeric(18,2) NOT NULL CHECK (amount > 0),
    currency          char(3) NOT NULL,
    transaction_date  date NOT NULL,
    recorded_by       uuid NOT NULL REFERENCES users(id),
    created_at        timestamptz NOT NULL DEFAULT now(),
    voided_at         timestamptz,
    voided_by         uuid REFERENCES users(id),
    void_reason       text
);
CREATE INDEX project_expenses_project_idx ON project_expenses (project_id, transaction_date);

CREATE TABLE documents (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id         uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    phase_id           uuid REFERENCES project_phases(id) ON DELETE SET NULL,
    task_id            uuid REFERENCES tasks(id) ON DELETE SET NULL,
    milestone_id       uuid REFERENCES milestones(id) ON DELETE SET NULL,
    expense_id         uuid REFERENCES project_expenses(id) ON DELETE SET NULL,
    category           text NOT NULL CHECK (category IN ('CONTRACT','PROPOSAL','TECHNICAL_DOCUMENT','INVOICE','REPORT','DRAWING','PHOTOGRAPH','COMPLETION_CERTIFICATE','OTHER')),
    title              text NOT NULL,
    description        text NOT NULL DEFAULT '',
    original_filename  text NOT NULL,
    content_type       text NOT NULL,
    size_bytes         bigint NOT NULL CHECK (size_bytes > 0),
    storage_key        text NOT NULL UNIQUE,
    checksum_sha256    text NOT NULL,
    client_visible     boolean NOT NULL DEFAULT false,
    published_at       timestamptz,
    uploaded_by        uuid NOT NULL REFERENCES users(id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz,
    deleted_by         uuid REFERENCES users(id)
);
CREATE INDEX documents_project_idx ON documents (project_id, created_at DESC);
CREATE INDEX documents_task_idx ON documents (task_id);

CREATE TABLE project_updates (
    id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id           uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title                text NOT NULL,
    summary              text NOT NULL DEFAULT '',
    period_start         date NOT NULL,
    period_end           date NOT NULL,
    progress_snapshot    numeric(5,2) NOT NULL DEFAULT 0,
    completed_activities text NOT NULL DEFAULT '',
    ongoing_activities   text NOT NULL DEFAULT '',
    upcoming_activities  text NOT NULL DEFAULT '',
    challenges           text NOT NULL DEFAULT '',
    corrective_actions   text NOT NULL DEFAULT '',
    client_visible       boolean NOT NULL DEFAULT false,
    status               text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','PUBLISHED')),
    published_at         timestamptz,
    author_id            uuid NOT NULL REFERENCES users(id),
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    CHECK (period_end >= period_start)
);
CREATE INDEX project_updates_project_idx ON project_updates (project_id, period_end DESC);

CREATE TABLE project_update_photos (
    update_id    uuid NOT NULL REFERENCES project_updates(id) ON DELETE CASCADE,
    document_id  uuid NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
    PRIMARY KEY (update_id, document_id)
);

CREATE TABLE project_reports (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title            text NOT NULL,
    period_start     date NOT NULL,
    period_end       date NOT NULL,
    storage_key      text NOT NULL UNIQUE,
    size_bytes       bigint NOT NULL,
    client_visible   boolean NOT NULL DEFAULT false,
    published_at     timestamptz,
    generated_by     uuid NOT NULL REFERENCES users(id),
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (period_end >= period_start)
);
CREATE INDEX project_reports_project_idx ON project_reports (project_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- Client sharing
-- ---------------------------------------------------------------------------
CREATE TABLE client_access_links (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id             uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    token_hash             bytea NOT NULL UNIQUE,
    label                  text NOT NULL DEFAULT '',
    password_hash          text,
    expires_at             timestamptz,
    can_view_overview      boolean NOT NULL DEFAULT true,
    can_view_schedule      boolean NOT NULL DEFAULT true,
    can_view_milestones    boolean NOT NULL DEFAULT true,
    can_view_updates       boolean NOT NULL DEFAULT true,
    can_view_documents     boolean NOT NULL DEFAULT true,
    can_view_photos        boolean NOT NULL DEFAULT true,
    can_view_reports       boolean NOT NULL DEFAULT true,
    can_view_budget        boolean NOT NULL DEFAULT false,
    can_approve_milestones boolean NOT NULL DEFAULT false,
    notify_email           text NOT NULL DEFAULT '',
    notify_milestones      boolean NOT NULL DEFAULT true,
    notify_progress        boolean NOT NULL DEFAULT true,
    notify_delays          boolean NOT NULL DEFAULT true,
    notify_reports         boolean NOT NULL DEFAULT true,
    notify_documents       boolean NOT NULL DEFAULT true,
    notify_updates         boolean NOT NULL DEFAULT true,
    last_used_at           timestamptz,
    use_count              int NOT NULL DEFAULT 0,
    revoked_at             timestamptz,
    revoked_by             uuid REFERENCES users(id),
    created_by             uuid NOT NULL REFERENCES users(id),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_access_links_project_idx ON client_access_links (project_id);

CREATE TABLE client_sessions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    link_id     uuid NOT NULL REFERENCES client_access_links(id) ON DELETE CASCADE,
    token_hash  bytea NOT NULL UNIQUE,
    expires_at  timestamptz NOT NULL,
    ip          text NOT NULL DEFAULT '',
    user_agent  text NOT NULL DEFAULT '',
    revoked_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_sessions_link_idx ON client_sessions (link_id);

CREATE TABLE client_access_logs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    link_id     uuid REFERENCES client_access_links(id) ON DELETE CASCADE,
    session_id  uuid REFERENCES client_sessions(id) ON DELETE SET NULL,
    event       text NOT NULL,
    detail      text NOT NULL DEFAULT '',
    ip          text NOT NULL DEFAULT '',
    user_agent  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX client_access_logs_link_idx ON client_access_logs (link_id, created_at DESC);

CREATE TABLE project_approvals (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id       uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    milestone_id     uuid NOT NULL REFERENCES milestones(id) ON DELETE CASCADE,
    status           text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','APPROVED','REJECTED','SUPERSEDED')),
    requested_by     uuid REFERENCES users(id),
    requested_at     timestamptz NOT NULL DEFAULT now(),
    decided_at       timestamptz,
    decided_by_name  text,
    decided_via_link uuid REFERENCES client_access_links(id) ON DELETE SET NULL,
    comments         text NOT NULL DEFAULT ''
);
CREATE INDEX project_approvals_milestone_idx ON project_approvals (milestone_id, requested_at DESC);
CREATE UNIQUE INDEX project_approvals_pending_uq ON project_approvals (milestone_id) WHERE status = 'PENDING';

-- ---------------------------------------------------------------------------
-- Audit, notifications, outbox, settings
-- ---------------------------------------------------------------------------
CREATE TABLE activity_logs (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_type   text NOT NULL CHECK (actor_type IN ('USER','CLIENT','SYSTEM')),
    actor_id     uuid,
    actor_name   text NOT NULL DEFAULT '',
    action       text NOT NULL,
    entity_type  text NOT NULL,
    entity_id    uuid,
    project_id   uuid REFERENCES projects(id) ON DELETE SET NULL,
    before_data  jsonb,
    after_data   jsonb,
    metadata     jsonb,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX activity_logs_project_idx ON activity_logs (project_id, created_at DESC);
CREATE INDEX activity_logs_entity_idx ON activity_logs (entity_type, entity_id);
CREATE INDEX activity_logs_created_idx ON activity_logs (created_at DESC);

-- Audit records are append-only through ordinary application operations.
CREATE FUNCTION activity_logs_immutable() RETURNS trigger AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        -- Allow only the FK cascade that nulls project_id when a project row is physically removed.
        IF NEW.project_id IS NULL AND OLD.project_id IS NOT NULL
           AND NEW.action = OLD.action AND NEW.entity_id IS NOT DISTINCT FROM OLD.entity_id
           AND NEW.before_data IS NOT DISTINCT FROM OLD.before_data
           AND NEW.after_data IS NOT DISTINCT FROM OLD.after_data THEN
            RETURN NEW;
        END IF;
    END IF;
    RAISE EXCEPTION 'activity_logs is append-only';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER activity_logs_no_update BEFORE UPDATE OR DELETE ON activity_logs
    FOR EACH ROW EXECUTE FUNCTION activity_logs_immutable();

CREATE TABLE notifications (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type         text NOT NULL,
    title        text NOT NULL,
    body         text NOT NULL DEFAULT '',
    project_id   uuid REFERENCES projects(id) ON DELETE CASCADE,
    entity_type  text NOT NULL DEFAULT '',
    entity_id    uuid,
    read_at      timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notifications_user_idx ON notifications (user_id, created_at DESC);

CREATE TABLE notification_preferences (
    user_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type     text NOT NULL,
    in_app   boolean NOT NULL DEFAULT true,
    email    boolean NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, type)
);

CREATE TABLE outbox_events (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_type      text NOT NULL,
    aggregate_type  text NOT NULL,
    aggregate_id    uuid,
    project_id      uuid,
    payload         jsonb NOT NULL DEFAULT '{}'::jsonb,
    status          text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','DONE','FAILED')),
    attempts        int NOT NULL DEFAULT 0,
    last_error      text,
    available_at    timestamptz NOT NULL DEFAULT now(),
    created_at      timestamptz NOT NULL DEFAULT now(),
    processed_at    timestamptz
);
CREATE INDEX outbox_events_pending_idx ON outbox_events (available_at) WHERE status = 'PENDING';

CREATE TABLE email_deliveries (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    outbox_event_id  uuid REFERENCES outbox_events(id) ON DELETE SET NULL,
    to_address       text NOT NULL,
    subject          text NOT NULL,
    body_text        text NOT NULL,
    status           text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','SENT','FAILED')),
    attempts         int NOT NULL DEFAULT 0,
    last_error       text,
    next_attempt_at  timestamptz NOT NULL DEFAULT now(),
    sent_at          timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX email_deliveries_pending_idx ON email_deliveries (next_attempt_at) WHERE status = 'PENDING';

CREATE TABLE system_settings (
    key         text PRIMARY KEY,
    value       jsonb NOT NULL,
    updated_by  uuid REFERENCES users(id),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

INSERT INTO system_settings (key, value) VALUES
    ('company_name', '"Your Company Ltd"'),
    ('company_tagline', '"Project Delivery"'),
    ('brand_color', '"#1d4ed8"'),
    ('portal_poll_seconds', '45'),
    ('pm_can_create_projects', 'true'),
    ('significant_progress_threshold', '10'),
    ('max_progress_adjustment', '20');
