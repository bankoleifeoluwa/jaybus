package service

import (
	"context"
	"sort"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

type DashboardService struct {
	*Deps
	progress *ProgressService
}

type DashboardFilter struct {
	ManagerID *uuid.UUID
	ClientID  *uuid.UUID
	Status    []string
	Priority  string
	From, To  *models.Date
}

type ProjectHealth struct {
	ID              uuid.UUID   `json:"id"`
	Reference       string      `json:"reference"`
	Name            string      `json:"name"`
	ClientName      string      `json:"client_name"`
	ManagerName     *string     `json:"manager_name"`
	Status          string      `json:"status"`
	Priority        string      `json:"priority"`
	Progress        float64     `json:"progress"`
	PlannedProgress float64     `json:"planned_progress"`
	Variance        float64     `json:"variance"`
	PlannedEnd      models.Date `json:"planned_end_date"`
	ForecastEnd     models.Date `json:"forecast_end_date"`
	SlipDays        int         `json:"slip_days"`
	Behind          bool        `json:"behind_schedule"`
	Budget          *float64    `json:"budget,omitempty"`
	Spent           *float64    `json:"spent,omitempty"`
	Currency        string      `json:"currency"`
	OverdueTasks    int         `json:"overdue_tasks"`
	AwaitingApproval int        `json:"awaiting_approval"`
}

type Attention struct {
	ProjectID uuid.UUID `json:"project_id"`
	Name      string    `json:"name"`
	Reference string    `json:"reference"`
	Reasons   []string  `json:"reasons"`
	Severity  int       `json:"severity"`
}

type Deadline struct {
	Kind      string      `json:"kind"` // TASK | MILESTONE
	ID        uuid.UUID   `json:"id"`
	Title     string      `json:"title"`
	ProjectID uuid.UUID   `json:"project_id"`
	Project   string      `json:"project_name"`
	Date      models.Date `json:"date"`
	Status    string      `json:"status"`
	Assignee  *string     `json:"assignee_name"`
}

type Workload struct {
	ManagerID      uuid.UUID `json:"manager_id"`
	ManagerName    string    `json:"manager_name"`
	ActiveProjects int       `json:"active_projects"`
	OpenTasks      int       `json:"open_tasks"`
	OverdueTasks   int       `json:"overdue_tasks"`
	BehindProjects int       `json:"behind_projects"`
}

type MoneyByCurrency map[string]float64

type Dashboard struct {
	KPIs struct {
		Total             int             `json:"total"`
		Active            int             `json:"active"`
		Completed         int             `json:"completed"`
		Delayed           int             `json:"delayed"`
		OnHold            int             `json:"on_hold"`
		NearingCompletion int             `json:"nearing_completion"`
		AwaitingApproval  int             `json:"awaiting_approval"`
		BehindSchedule    int             `json:"behind_schedule"`
		Budget            MoneyByCurrency `json:"budget,omitempty"`
		Spent             MoneyByCurrency `json:"spent,omitempty"`
	} `json:"kpis"`
	ShowFinancials     bool                 `json:"show_financials"`
	StatusDistribution map[string]int       `json:"status_distribution"`
	Projects           []ProjectHealth      `json:"projects"`
	UpcomingDeadlines  []Deadline           `json:"upcoming_deadlines"`
	OverdueTasks       []models.Task        `json:"overdue_tasks"`
	RecentActivity     []models.ActivityLog `json:"recent_activity"`
	Workload           []Workload           `json:"workload"`
	Attention          []Attention          `json:"attention"`
	Today              models.Date          `json:"today"`
}

func isActiveStatus(s string) bool {
	return s == "ACTIVE" || s == "DELAYED" || s == "PLANNED" || s == "ON_HOLD"
}

// Get computes the executive dashboard from live records for the projects visible to the actor.
func (s *DashboardService) Get(ctx context.Context, actor models.Actor, f DashboardFilter) (*Dashboard, error) {
	pf := repository.ProjectFilter{ViewerID: actor.ID, Status: f.Status, Priority: f.Priority, ClientID: f.ClientID, ManagerID: f.ManagerID, From: f.From, To: f.To}
	if !actor.IsAdmin() {
		pf.VisibleSQL = func(param string) string { return visibleProjectsSQL(actor, param) }
	}
	projects, _, err := repository.ListProjects(ctx, s.DB, pf)
	if err != nil {
		return nil, err
	}
	today := s.today()
	db := &Dashboard{StatusDistribution: map[string]int{}, Projects: []ProjectHealth{}, UpcomingDeadlines: []Deadline{}, OverdueTasks: []models.Task{},
		Workload: []Workload{}, Attention: []Attention{}, Today: today, ShowFinancials: actor.IsAdmin() || actor.Role == models.RoleProjectManager}
	db.KPIs.Budget, db.KPIs.Spent = MoneyByCurrency{}, MoneyByCurrency{}
	ids := make([]uuid.UUID, 0, len(projects))
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	if len(ids) == 0 {
		db.RecentActivity = []models.ActivityLog{}
		return db, nil
	}

	// Bulk loads
	allTasks, err := repository.ListTasks(ctx, s.DB, repository.TaskFilter{ProjectIDs: ids, Limit: 100000})
	if err != nil {
		return nil, err
	}
	tasksBy := map[uuid.UUID][]models.Task{}
	for _, t := range allTasks {
		tasksBy[t.ProjectID] = append(tasksBy[t.ProjectID], t)
	}
	phases, err := bulkPhases(ctx, s, ids)
	if err != nil {
		return nil, err
	}
	baselines, err := bulkBaselines(ctx, s, ids)
	if err != nil {
		return nil, err
	}
	spent, err := bulkSpent(ctx, s, ids)
	if err != nil {
		return nil, err
	}
	msRows, err := s.DB.Query(ctx, `SELECT m.id, m.project_id, m.title, m.target_date, m.status FROM milestones m WHERE m.project_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	type msRow struct {
		ID, ProjectID uuid.UUID
		Title, Status string
		Target        models.Date
	}
	var milestones []msRow
	for msRows.Next() {
		var m msRow
		if err := msRows.Scan(&m.ID, &m.ProjectID, &m.Title, &m.Target, &m.Status); err != nil {
			msRows.Close()
			return nil, err
		}
		milestones = append(milestones, m)
	}
	msRows.Close()
	awaiting, overdueMs := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, m := range milestones {
		if m.Status == models.MilestoneAwaitingApproval {
			awaiting[m.ProjectID]++
		}
		if m.Status == models.MilestoneOverdue {
			overdueMs[m.ProjectID]++
		}
	}

	names := map[uuid.UUID]string{}
	workload := map[uuid.UUID]*Workload{}
	horizon := today.AddDays(30)
	for _, p := range projects {
		names[p.ID] = p.Name
		tasks := tasksBy[p.ID]
		published := PublishedProgress(p.CalculatedProgress, p.ActiveAdjustment)
		var planned float64
		ref := p.PlannedEndDate
		if bl, ok := baselines[p.ID]; ok {
			cancelled := map[uuid.UUID]bool{}
			for _, t := range tasks {
				if t.Status == models.TaskCancelled {
					cancelled[t.ID] = true
				}
			}
			bp, bt := baselineToPlan(bl.Items, cancelled)
			planned = ComputePlannedProgress(bp, bt, today)
			ref = bl.PlannedEndDate
		} else {
			planned = ComputePlannedProgress(toPPhases(phases[p.ID]), toPTasks(tasks), today)
		}
		forecast := ForecastCompletion(tasks, today, p.PlannedEndDate)
		if p.ActualEndDate != nil {
			forecast = *p.ActualEndDate
		}
		slip := ref.DaysUntil(forecast)
		if slip < 0 {
			slip = 0
		}
		active := isActiveStatus(p.Status)
		variance := round2(published - planned)
		behind := active && (variance <= -behindThreshold || slip > 0)
		h := ProjectHealth{ID: p.ID, Reference: p.Reference, Name: p.Name, ClientName: p.ClientName, ManagerName: p.ManagerName, Status: p.Status,
			Priority: p.Priority, Progress: published, PlannedProgress: planned, Variance: variance, PlannedEnd: p.PlannedEndDate, ForecastEnd: forecast,
			SlipDays: slip, Behind: behind, Currency: p.Currency, AwaitingApproval: awaiting[p.ID]}
		canFinance := actor.IsAdmin() || (p.ManagerID != nil && *p.ManagerID == actor.ID)
		if canFinance {
			b, sp := p.Budget, spent[p.ID]
			h.Budget, h.Spent = &b, &sp
			db.KPIs.Budget[p.Currency] += p.Budget
			db.KPIs.Spent[p.Currency] += sp
		}
		openTasks := 0
		for _, t := range tasks {
			if !t.Active() {
				continue
			}
			openTasks++
			if t.DueDate.Before(today) {
				h.OverdueTasks++
				if len(db.OverdueTasks) < 200 {
					t.IsOverdue = true
					db.OverdueTasks = append(db.OverdueTasks, t)
				}
			} else if !t.DueDate.After(horizon) && active {
				db.UpcomingDeadlines = append(db.UpcomingDeadlines, Deadline{Kind: "TASK", ID: t.ID, Title: t.Title, ProjectID: p.ID, Project: p.Name,
					Date: t.DueDate, Status: t.Status, Assignee: t.AssigneeName})
			}
		}
		db.Projects = append(db.Projects, h)

		// KPIs
		db.KPIs.Total++
		db.StatusDistribution[p.Status]++
		switch p.Status {
		case "ACTIVE":
			db.KPIs.Active++
		case "DELAYED":
			db.KPIs.Active++
			db.KPIs.Delayed++
		case "COMPLETED":
			db.KPIs.Completed++
		case "ON_HOLD":
			db.KPIs.OnHold++
		}
		if behind {
			db.KPIs.BehindSchedule++
			if p.Status != "DELAYED" {
				db.KPIs.Delayed++
			}
		}
		if active && published >= 80 {
			db.KPIs.NearingCompletion++
		}
		if awaiting[p.ID] > 0 {
			db.KPIs.AwaitingApproval++
		}

		// Workload
		if p.ManagerID != nil && active {
			w := workload[*p.ManagerID]
			if w == nil {
				w = &Workload{ManagerID: *p.ManagerID, ManagerName: deref(p.ManagerName)}
				workload[*p.ManagerID] = w
			}
			w.ActiveProjects++
			w.OpenTasks += openTasks
			w.OverdueTasks += h.OverdueTasks
			if behind {
				w.BehindProjects++
			}
		}

		// Attention
		var reasons []string
		sev := 0
		if p.Status == "DELAYED" {
			reasons, sev = append(reasons, "Marked as delayed"), sev+3
		}
		if active && variance <= -behindThreshold {
			reasons, sev = append(reasons, "Work is "+fmtPts(-variance)+" behind the plan"), sev+2
		}
		if active && slip > 0 {
			reasons, sev = append(reasons, "Forecast finish "+itoa(slip)+" days late"), sev+2
		}
		if overdueMs[p.ID] > 0 {
			reasons, sev = append(reasons, itoa(overdueMs[p.ID])+" overdue milestone(s)"), sev+2
		}
		if h.OverdueTasks > 0 && active {
			reasons, sev = append(reasons, itoa(h.OverdueTasks)+" overdue task(s)"), sev+1
		}
		if canFinance && p.Budget > 0 && spent[p.ID] > 0.9*p.Budget && active {
			reasons, sev = append(reasons, "Budget "+fmtPts(100*spent[p.ID]/p.Budget)+"% used"), sev+2
		}
		if p.Status == "ON_HOLD" {
			reasons, sev = append(reasons, "On hold"), sev+1
		}
		if awaiting[p.ID] > 0 {
			reasons = append(reasons, itoa(awaiting[p.ID])+" milestone(s) awaiting client approval")
		}
		if sev > 0 {
			db.Attention = append(db.Attention, Attention{ProjectID: p.ID, Name: p.Name, Reference: p.Reference, Reasons: reasons, Severity: sev})
		}
	}
	for _, m := range milestones {
		if m.Status == models.MilestoneCompleted || m.Status == models.MilestoneApproved {
			continue
		}
		if !m.Target.Before(today) && !m.Target.After(horizon) {
			db.UpcomingDeadlines = append(db.UpcomingDeadlines, Deadline{Kind: "MILESTONE", ID: m.ID, Title: m.Title, ProjectID: m.ProjectID, Project: names[m.ProjectID], Date: m.Target, Status: m.Status})
		}
	}
	sort.Slice(db.UpcomingDeadlines, func(i, j int) bool { return db.UpcomingDeadlines[i].Date.Before(db.UpcomingDeadlines[j].Date) })
	if len(db.UpcomingDeadlines) > 25 {
		db.UpcomingDeadlines = db.UpcomingDeadlines[:25]
	}
	sort.Slice(db.OverdueTasks, func(i, j int) bool { return db.OverdueTasks[i].DueDate.Before(db.OverdueTasks[j].DueDate) })
	if len(db.OverdueTasks) > 25 {
		db.OverdueTasks = db.OverdueTasks[:25]
	}
	sort.Slice(db.Attention, func(i, j int) bool { return db.Attention[i].Severity > db.Attention[j].Severity })
	for _, w := range workload {
		db.Workload = append(db.Workload, *w)
	}
	sort.Slice(db.Workload, func(i, j int) bool { return db.Workload[i].ActiveProjects > db.Workload[j].ActiveProjects })
	if !db.ShowFinancials {
		db.KPIs.Budget, db.KPIs.Spent = nil, nil
	}

	db.RecentActivity, err = recentActivity(ctx, s, ids)
	return db, err
}

func bulkPhases(ctx context.Context, s *DashboardService, ids []uuid.UUID) (map[uuid.UUID][]models.Phase, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, project_id, weight, status, start_date, end_date FROM project_phases WHERE project_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID][]models.Phase{}
	for rows.Next() {
		var p models.Phase
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.Weight, &p.Status, &p.StartDate, &p.EndDate); err != nil {
			return nil, err
		}
		out[p.ProjectID] = append(out[p.ProjectID], p)
	}
	return out, rows.Err()
}

func bulkBaselines(ctx context.Context, s *DashboardService, ids []uuid.UUID) (map[uuid.UUID]*models.Baseline, error) {
	rows, err := s.DB.Query(ctx, `SELECT id, project_id, planned_end_date FROM project_baselines WHERE is_current AND project_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]*models.Baseline{}
	byID := map[uuid.UUID]*models.Baseline{}
	var bids []uuid.UUID
	for rows.Next() {
		b := &models.Baseline{}
		if err := rows.Scan(&b.ID, &b.ProjectID, &b.PlannedEndDate); err != nil {
			rows.Close()
			return nil, err
		}
		out[b.ProjectID], byID[b.ID] = b, b
		bids = append(bids, b.ID)
	}
	rows.Close()
	if len(bids) == 0 {
		return out, nil
	}
	items, err := s.DB.Query(ctx, `SELECT baseline_id, item_type, item_id, parent_id, name, start_date, end_date, weight FROM baseline_items WHERE baseline_id = ANY($1)`, bids)
	if err != nil {
		return nil, err
	}
	defer items.Close()
	for items.Next() {
		var it models.BaselineItem
		if err := items.Scan(&it.BaselineID, &it.ItemType, &it.ItemID, &it.ParentID, &it.Name, &it.StartDate, &it.EndDate, &it.Weight); err != nil {
			return nil, err
		}
		byID[it.BaselineID].Items = append(byID[it.BaselineID].Items, it)
	}
	return out, items.Err()
}

func bulkSpent(ctx context.Context, s *DashboardService, ids []uuid.UUID) (map[uuid.UUID]float64, error) {
	rows, err := s.DB.Query(ctx, `SELECT e.project_id, COALESCE(sum(e.amount),0)::float8 FROM project_expenses e JOIN projects p ON p.id = e.project_id
		WHERE e.project_id = ANY($1) AND e.voided_at IS NULL AND e.currency = p.currency GROUP BY e.project_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]float64{}
	for rows.Next() {
		var id uuid.UUID
		var v float64
		if err := rows.Scan(&id, &v); err != nil {
			return nil, err
		}
		out[id] = round2(v)
	}
	return out, rows.Err()
}

func recentActivity(ctx context.Context, s *DashboardService, ids []uuid.UUID) ([]models.ActivityLog, error) {
	rows, err := s.DB.Query(ctx, `SELECT a.id, a.actor_type, a.actor_id, a.actor_name, a.action, a.entity_type, a.entity_id, a.project_id, a.created_at, p.name
		FROM activity_logs a JOIN projects p ON p.id = a.project_id WHERE a.project_id = ANY($1) ORDER BY a.created_at DESC LIMIT 20`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.ActivityLog{}
	for rows.Next() {
		var a models.ActivityLog
		var pname string
		if err := rows.Scan(&a.ID, &a.ActorType, &a.ActorID, &a.ActorName, &a.Action, &a.EntityType, &a.EntityID, &a.ProjectID, &a.CreatedAt, &pname); err != nil {
			return nil, err
		}
		a.Metadata = jsonOrNil(map[string]string{"project_name": pname})
		out = append(out, a)
	}
	return out, rows.Err()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func fmtPts(f float64) string {
	r := round2(f)
	whole := int(r)
	frac := int((r-float64(whole))*10 + 0.5)
	if frac >= 10 {
		whole++
		frac = 0
	}
	if frac == 0 {
		return itoa(whole)
	}
	return itoa(whole) + "." + itoa(frac)
}

// ---------------------------------------------------------------------------
// Calendar
// ---------------------------------------------------------------------------

type CalendarEvent struct {
	Kind      string      `json:"kind"`
	ID        uuid.UUID   `json:"id"`
	Title     string      `json:"title"`
	ProjectID uuid.UUID   `json:"project_id"`
	Project   string      `json:"project_name"`
	Start     models.Date `json:"start"`
	End       models.Date `json:"end"`
	Status    string      `json:"status"`
	Overdue   bool        `json:"overdue"`
	Mine      bool        `json:"mine"`
}

func (s *DashboardService) Calendar(ctx context.Context, actor models.Actor, from, to models.Date, mineOnly bool) ([]CalendarEvent, error) {
	tf := repository.TaskFilter{DueAfter: &from, ExcludeArchived: true, Limit: 2000, ViewerID: actor.ID}
	if !actor.IsAdmin() {
		tf.VisibleSQL = func(param string) string { return visibleProjectsSQL(actor, param) }
	}
	if mineOnly {
		tf.AssigneeID = &actor.ID
	}
	tasks, err := repository.ListTasks(ctx, s.DB, tf)
	if err != nil {
		return nil, err
	}
	today := s.today()
	out := []CalendarEvent{}
	for _, t := range tasks {
		if t.StartDate.After(to) || t.Status == models.TaskCancelled {
			continue
		}
		out = append(out, CalendarEvent{Kind: "TASK", ID: t.ID, Title: t.Title, ProjectID: t.ProjectID, Project: t.ProjectName, Start: t.StartDate, End: t.DueDate,
			Status: t.Status, Overdue: t.Active() && t.DueDate.Before(today), Mine: t.AssigneeID != nil && *t.AssigneeID == actor.ID})
	}
	if !mineOnly {
		vis := "TRUE"
		args := []any{from, to}
		if !actor.IsAdmin() {
			vis = visibleProjectsSQL(actor, "$3")
			args = append(args, actor.ID)
		}
		rows, err := s.DB.Query(ctx, `SELECT m.id, m.title, m.project_id, p.name, m.target_date, m.status FROM milestones m JOIN projects p ON p.id = m.project_id
			WHERE p.archived_at IS NULL AND m.target_date BETWEEN $1 AND $2 AND `+vis, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var e CalendarEvent
			if err := rows.Scan(&e.ID, &e.Title, &e.ProjectID, &e.Project, &e.Start, &e.Status); err != nil {
				return nil, err
			}
			e.Kind, e.End = "MILESTONE", e.Start
			e.Overdue = e.Status == models.MilestoneOverdue
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}
