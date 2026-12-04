DROP TABLE IF EXISTS system_settings, email_deliveries, outbox_events, notification_preferences, notifications CASCADE;
DROP TRIGGER IF EXISTS activity_logs_no_update ON activity_logs;
DROP TABLE IF EXISTS activity_logs CASCADE;
DROP FUNCTION IF EXISTS activity_logs_immutable();
DROP TABLE IF EXISTS project_approvals, client_access_logs, client_sessions, client_access_links CASCADE;
DROP TABLE IF EXISTS project_reports, project_update_photos, project_updates, documents, project_expenses CASCADE;
DROP TABLE IF EXISTS progress_adjustments, baseline_items, project_baselines CASCADE;
DROP TABLE IF EXISTS milestones, task_comments, task_dependencies, tasks, project_phases CASCADE;
DROP TABLE IF EXISTS project_members, projects, clients, employee_sessions, users CASCADE;
