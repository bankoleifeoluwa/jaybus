// Package seed loads clearly-labelled DEVELOPMENT/DEMO data through the service layer so that progress,
// audit and outbox records are produced exactly as in real use. It refuses to run in production.
package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/security"
	"github.com/company/projectsystem/internal/service"
)

func p[T any](v T) *T { return &v }

// CreateAdmin bootstraps the first administrator (production-safe; password from the environment).
func CreateAdmin(ctx context.Context, svc *service.Services, email, name, password string) error {
	if email == "" {
		return errors.New("-email is required")
	}
	if msg := security.ValidatePasswordStrength(password); msg != "" {
		return fmt.Errorf("ADMIN_PASSWORD %s", msg)
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	u := &models.User{Email: email, FullName: name, PasswordHash: hash, Role: models.RoleSuperAdmin, IsActive: true}
	return repository.InsertUser(ctx, svc.Deps.DB, u)
}

// BootstrapAdmin creates the first administrator, but only while the users table is empty, so it is safe to leave
// configured. It fails loudly on a weak password so a misconfigured deployment is noticed immediately.
func BootstrapAdmin(ctx context.Context, svc *service.Services, email, name, password string) (bool, error) {
	var n int
	if err := svc.Deps.DB.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	if name == "" {
		name = "Administrator"
	}
	if msg := security.ValidatePasswordStrength(password); msg != "" {
		return false, fmt.Errorf("bootstrap administrator: BOOTSTRAP_ADMIN_PASSWORD %s (use at least 10 characters with an upper-case letter, a lower-case letter and a number, then redeploy)", msg)
	}
	if err := CreateAdmin(ctx, svc, email, name, password); err != nil {
		return false, fmt.Errorf("bootstrap administrator: %w", err)
	}
	return true, nil
}

// Run seeds demo data. Passwords come from SEED_PASSWORD or are randomly generated and printed once.
func Run(ctx context.Context, svc *service.Services, log *slog.Logger) (err error) {
	if svc.Deps.Cfg.IsProduction() {
		return errors.New("refusing to seed demo data when APP_ENV=production")
	}
	var n int
	if err = svc.Deps.DB.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		log.Info("seed skipped: users already exist")
		return nil
	}
	password := os.Getenv("SEED_PASSWORD")
	if password == "" {
		tok, _ := security.NewToken()
		password = "Demo-" + tok[:12] + "9a"
	}
	if msg := security.ValidatePasswordStrength(password); msg != "" {
		return fmt.Errorf("SEED_PASSWORD %s", msg)
	}
	hash, err := security.HashPassword(password)
	if err != nil {
		return err
	}
	mk := func(email, name, role, title string) (*models.User, error) {
		u := &models.User{Email: email, FullName: name, PasswordHash: hash, Role: role, JobTitle: title, IsActive: true}
		return u, repository.InsertUser(ctx, svc.Deps.DB, u)
	}
	admin, err := mk("admin@demo.local", "Demo Administrator", models.RoleSuperAdmin, "Operations Director")
	if err != nil {
		return err
	}
	pm1, _ := mk("pm.adaeze@demo.local", "Adaeze Okafor (demo)", models.RoleProjectManager, "Senior Project Manager")
	pm2, _ := mk("pm.tunde@demo.local", "Tunde Bakare (demo)", models.RoleProjectManager, "Project Manager")
	s1, _ := mk("staff.ifeoma@demo.local", "Ifeoma Eze (demo)", models.RoleStaff, "Site Engineer")
	s2, _ := mk("staff.musa@demo.local", "Musa Danladi (demo)", models.RoleStaff, "Electrical Technician")
	s3, err := mk("staff.grace@demo.local", "Grace Adeyemi (demo)", models.RoleStaff, "Procurement Officer")
	if err != nil {
		return err
	}
	A := models.Actor{ID: admin.ID, Name: admin.FullName, Role: admin.Role}
	PM1 := models.Actor{ID: pm1.ID, Name: pm1.FullName, Role: pm1.Role}
	PM2 := models.Actor{ID: pm2.ID, Name: pm2.FullName, Role: pm2.Role}

	if _, err := svc.Settings.Update(ctx, A, map[string]json.RawMessage{"company_name": json.RawMessage(`"Jaybus"`),
		"company_tagline": json.RawMessage(`"Project Delivery Portal (demo data)"`)}); err != nil {
		return err
	}

	c1, err := svc.Clients.Create(ctx, A, service.ClientInput{Name: p("[DEMO] Northwind Utilities"), Address: p("12 Marina Road, Lagos"),
		Contacts: &[]service.ContactInput{
			{Name: "Kemi Lawson", Role: "Programme manager", Email: "kemi.lawson@example.com", Phone: "+234 800 000 0001"},
			{Name: "Tobi Adebayo", Role: "Finance contact", Email: "tobi.adebayo@example.com"},
		}})
	if err != nil {
		return err
	}
	c2, err := svc.Clients.Create(ctx, A, service.ClientInput{Name: p("[DEMO] Harbour Logistics"),
		Contacts: &[]service.ContactInput{{Name: "Daniel Mensah", Email: "d.mensah@example.com"}}})
	if err != nil {
		return err
	}

	today := models.DateOf(time.Now())
	start := today.AddDays(-45)

	// ---- Project 1: substation upgrade (active, with baseline) ----
	pr1, err := svc.Projects.Create(ctx, A, service.ProjectInput{Name: p("33kV Substation Upgrade"), ClientID: &c1.ID, ManagerID: &pm1.ID,
		Description: p("Replacement of switchgear and transformers at the Ikeja substation, including civil works and commissioning."),
		StartDate:   &start, PlannedEndDate: p(start.AddDays(120)), Status: p("ACTIVE"), Priority: p("HIGH"), Location: p("Ikeja, Lagos"),
		Budget: p(185000000.0), Currency: p("NGN"), MemberIDs: []uuid.UUID{s1.ID, s2.ID, s3.ID}})
	if err != nil {
		return err
	}
	// spec describes a task; phases are created together with their first task (every phase needs at least one).
	spec := func(title string, assignee *uuid.UUID, w float64, s, e models.Date, pct int, status string) service.TaskInput {
		in := service.TaskInput{Title: &title, AssigneeID: assignee, Weight: &w, StartDate: &s, DueDate: &e, CompletionPct: &pct, Status: &status}
		if status == models.TaskCompleted {
			done := e
			in.ActualCompletionDate = &done // realistic history: finished on its due date
		}
		return in
	}
	ph := func(a models.Actor, pid uuid.UUID, name string, w float64, s, e models.Date, first service.TaskInput) (*models.Phase, *models.Task) {
		x, err := svc.Phases.Create(ctx, a, pid, service.PhaseInput{Name: &name, Weight: &w, StartDate: &s, EndDate: &e, FirstTask: &first})
		if err != nil {
			panic(fmt.Sprintf("seed phase %s: %v", name, err))
		}
		return x.Phase, x.FirstTask
	}
	tk := func(a models.Actor, pid, phase uuid.UUID, in service.TaskInput) *models.Task {
		in.PhaseID = &phase
		t, err := svc.Tasks.Create(ctx, a, pid, in)
		if err != nil {
			panic(fmt.Sprintf("seed task %s: %v", *in.Title, err))
		}
		return t
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("seed failed: %v", r)
		}
	}()
	p1a, t1 := ph(PM1, pr1.ID, "Site survey & design", 15, start, start.AddDays(20), spec("Site inspection", &s1.ID, 20, start, start.AddDays(6), 100, "COMPLETED"))
	t2 := tk(PM1, pr1.ID, p1a.ID, spec("Single-line diagram & design approval", &s1.ID, 30, start.AddDays(7), start.AddDays(20), 100, "COMPLETED"))
	p1b, t3 := ph(PM1, pr1.ID, "Procurement", 30, start.AddDays(10), start.AddDays(60), spec("Switchgear purchase order", &s3.ID, 30, start.AddDays(21), start.AddDays(35), 100, "COMPLETED"))
	t4 := tk(PM1, pr1.ID, p1b.ID, spec("Transformer delivery", &s3.ID, 40, start.AddDays(36), start.AddDays(60), 50, "IN_PROGRESS"))
	t5 := tk(PM1, pr1.ID, p1b.ID, spec("Cable & accessories delivery", &s3.ID, 30, start.AddDays(30), today.AddDays(-3), 70, "IN_PROGRESS"))
	p1c, t6 := ph(PM1, pr1.ID, "Installation", 40, start.AddDays(55), start.AddDays(105), spec("Civil works: plinths & trenches", &s1.ID, 30, start.AddDays(55), start.AddDays(75), 0, "TODO"))
	t7 := tk(PM1, pr1.ID, p1c.ID, spec("Switchgear installation", &s2.ID, 40, start.AddDays(76), start.AddDays(95), 0, "TODO"))
	t8 := tk(PM1, pr1.ID, p1c.ID, spec("Transformer installation", &s2.ID, 30, start.AddDays(76), start.AddDays(105), 0, "TODO"))
	p1d, t9 := ph(PM1, pr1.ID, "Testing & commissioning", 15, start.AddDays(100), start.AddDays(120), spec("Protection relay testing", &s2.ID, 50, start.AddDays(106), start.AddDays(114), 0, "TODO"))
	t10 := tk(PM1, pr1.ID, p1d.ID, spec("Energisation & handover", &s1.ID, 50, start.AddDays(115), start.AddDays(120), 0, "TODO"))
	sub := tk(PM1, pr1.ID, p1c.ID, spec("Site mobilisation checklist", &s1.ID, 1, start.AddDays(55), start.AddDays(57), 0, "TODO"))
	_, _ = svc.Tasks.Update(ctx, PM1, sub.ID, service.TaskInput{ParentTaskID: &t6.ID})
	for _, d := range [][3]any{{t1, t2, "FS"}, {t2, t3, "FS"}, {t3, t4, "FS"}, {t4, t8, "FS"}, {t6, t7, "FS"}, {t6, t8, "FS"}, {t7, t9, "FS"}, {t8, t9, "FS"}, {t9, t10, "FS"}, {t5, t6, "SS"}} {
		pred, succ := d[0].(*models.Task), d[1].(*models.Task)
		if _, err := svc.Tasks.AddDependency(ctx, PM1, succ.ID, service.DependencyInput{PredecessorID: pred.ID, Type: d[2].(string), Cascade: true}); err != nil {
			log.Warn("seed dependency", "err", err)
		}
	}
	m1, _ := svc.Milestones.Create(ctx, PM1, pr1.ID, service.MilestoneInput{Title: p("Design approved"), TargetDate: p(start.AddDays(20)), PhaseID: &p1a.ID, ClientVisible: p(true), ResponsibleID: &s1.ID})
	m2, _ := svc.Milestones.Create(ctx, PM1, pr1.ID, service.MilestoneInput{Title: p("All equipment on site"), TargetDate: p(start.AddDays(60)), PhaseID: &p1b.ID, ClientVisible: p(true), RequiresApproval: p(true), ResponsibleID: &s3.ID})
	_, _ = svc.Milestones.Create(ctx, PM1, pr1.ID, service.MilestoneInput{Title: p("Substation energised"), TargetDate: p(start.AddDays(120)), PhaseID: &p1d.ID, ClientVisible: p(true), RequiresApproval: p(true)})
	_, _ = svc.Milestones.Update(ctx, PM1, m1.ID, service.MilestoneInput{Status: p("COMPLETED"), CompletionNotes: p("Design pack signed off by client engineer."), ActualCompletionDate: p(start.AddDays(19))})
	_ = m2
	if _, err := svc.Baselines.Create(ctx, PM1, pr1.ID, ""); err != nil {
		log.Warn("seed baseline", "err", err)
	}
	// Schedule slip after baseline: transformer delivery pushed by a week (cascades to successors).
	_, _ = svc.Tasks.Update(ctx, PM1, t4.ID, service.TaskInput{DueDate: p(start.AddDays(67)), Cascade: true})
	_, _ = svc.Updates.Create(ctx, PM1, pr1.ID, service.UpdateInput{Title: p("Fortnightly update #3"), PeriodStart: p(today.AddDays(-14)), PeriodEnd: p(today),
		Summary: p("Procurement is progressing; transformer delivery is one week late due to port clearance."), CompletedActivities: p("Switchgear purchase order issued and confirmed."),
		OngoingActivities: p("Transformer shipping and customs clearance; cable deliveries."), UpcomingActivities: p("Civil works mobilisation."),
		Challenges: p("Port congestion delayed transformer clearance by 7 days."), CorrectiveActions: p("Engaged clearing agent for expedited release; civil works resequenced to start in parallel."),
		ClientVisible: p(true), Publish: true})
	for _, e := range []service.ExpenseInput{
		{Category: "EQUIPMENT", Description: "Switchgear deposit (40%)", Amount: 52000000, TransactionDate: start.AddDays(25)},
		{Category: "LABOUR", Description: "Survey & design fees", Amount: 8400000, TransactionDate: start.AddDays(18)},
		{Category: "TRANSPORT", Description: "Haulage of cable drums", Amount: 1250000, TransactionDate: today.AddDays(-5)},
	} {
		_, _ = svc.Expenses.Create(ctx, PM1, pr1.ID, e)
	}
	_, _ = svc.Progress.CreateAdjustment(ctx, PM1, pr1.ID, service.AdjustmentInput{Adjustment: p(2.0), Reason: "Transformer factory acceptance test completed; not yet captured as a task."})
	_, _ = svc.Tasks.Update(ctx, models.Actor{ID: s3.ID, Name: s3.FullName, Role: s3.Role}, t5.ID, service.TaskInput{CompletionPct: p(80)})
	_ = t10

	// ---- Project 2: warehouse fit-out (planned, PM2) ----
	s2start := today.AddDays(10)
	pr2, err := svc.Projects.Create(ctx, A, service.ProjectInput{Name: p("Warehouse Racking & Lighting Fit-out"), ClientID: &c2.ID, ManagerID: &pm2.ID,
		StartDate: &s2start, PlannedEndDate: p(s2start.AddDays(60)), Status: p("PLANNED"), Priority: p("NORMAL"), Location: p("Apapa, Lagos"),
		Budget: p(240000.0), Currency: p("USD"), MemberIDs: []uuid.UUID{s2.ID}})
	if err != nil {
		return err
	}
	ph(PM2, pr2.ID, "Design", 20, s2start, s2start.AddDays(14), spec("Racking layout", &s2.ID, 1, s2start, s2start.AddDays(10), 0, "TODO"))
	ph(PM2, pr2.ID, "Installation", 80, s2start.AddDays(15), s2start.AddDays(60), spec("LED high-bay installation", &s2.ID, 1, s2start.AddDays(15), s2start.AddDays(45), 0, "TODO"))
	_, _ = svc.Milestones.Create(ctx, PM2, pr2.ID, service.MilestoneInput{Title: p("Layout approved"), TargetDate: p(s2start.AddDays(14)), RequiresApproval: p(true)})

	// ---- Project 3: completed ----
	s3start := today.AddDays(-200)
	pr3, err := svc.Projects.Create(ctx, A, service.ProjectInput{Name: p("Head Office Solar PV (120 kWp)"), ClientID: &c1.ID, ManagerID: &pm2.ID,
		StartDate: &s3start, PlannedEndDate: p(s3start.AddDays(90)), Status: p("ACTIVE"), Priority: p("NORMAL"), Budget: p(98000.0), Currency: p("USD")})
	if err != nil {
		return err
	}
	r1, _ := ph(PM2, pr3.ID, "Delivery", 1, s3start, s3start.AddDays(90), spec("Panel & inverter installation", &s2.ID, 1, s3start, s3start.AddDays(80), 100, "COMPLETED"))
	tk(PM2, pr3.ID, r1.ID, spec("Grid-tie commissioning", &s2.ID, 1, s3start.AddDays(81), s3start.AddDays(88), 100, "COMPLETED"))
	_, _ = svc.Projects.Update(ctx, PM2, pr3.ID, service.ProjectInput{Status: p("COMPLETED"), ActualEndDate: p(s3start.AddDays(92))})

	fmt.Println("==================================================================")
	fmt.Println(" DEMO DATA LOADED — for local development only. NOT production credentials.")
	fmt.Println(" Users (all share the same demo password):")
	for _, e := range []string{admin.Email, pm1.Email, pm2.Email, s1.Email, s2.Email, s3.Email} {
		fmt.Println("   -", e)
	}
	fmt.Println(" Demo password:", password)
	fmt.Println("==================================================================")
	return nil
}
