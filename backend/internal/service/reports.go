package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/pdf"
	"github.com/company/projectsystem/internal/repository"
)

type ReportService struct {
	*Deps
	progress *ProgressService
	settings *SettingsService
}

type ReportInput struct {
	Title         string      `json:"title"`
	PeriodStart   models.Date `json:"period_start"`
	PeriodEnd     models.Date `json:"period_end"`
	ClientVisible bool        `json:"client_visible"`
	IncludeBudget bool        `json:"include_budget"`
}

const maxReportPhotos = 6

// buildData assembles report content exclusively from project records.
func (s *ReportService) buildData(ctx context.Context, actor models.Actor, p *models.Project, in ReportInput) (*pdf.ReportData, error) {
	st, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	client, err := repository.ClientByID(ctx, s.DB, p.ClientID)
	if err != nil {
		return nil, err
	}
	pv, err := s.progress.View(ctx, s.DB, p)
	if err != nil {
		return nil, err
	}
	d := &pdf.ReportData{
		CompanyName: st.CompanyName, Tagline: st.CompanyTagline, BrandColor: st.BrandColor, Title: in.Title,
		PeriodStart: in.PeriodStart.Format("2 Jan 2006"), PeriodEnd: in.PeriodEnd.Format("2 Jan 2006"), GeneratedAt: s.now(), GeneratedBy: actor.Name,
		ProjectName: p.Name, Reference: p.Reference, Status: p.Status, Priority: p.Priority, Location: p.Location, Description: p.Description,
		StartDate: p.StartDate.Format("2 Jan 2006"), PlannedEnd: p.PlannedEndDate.Format("2 Jan 2006"), ForecastEnd: pv.ForecastEndDate.Format("2 Jan 2006"),
		ClientName: client.Name, ClientContact: client.ContactName, ClientEmail: client.ContactEmail,
		PublishedProgress: pv.PublishedProgress, PlannedProgress: pv.PlannedProgress, CalculatedProgress: pv.CalculatedProgress, Adjustment: pv.Adjustment,
	}
	if p.ActualEndDate != nil {
		d.ActualEnd = p.ActualEndDate.Format("2 Jan 2006")
	}
	for _, ph := range pv.Phases {
		if ph.Included {
			d.Phases = append(d.Phases, pdf.Phase{Name: ph.Name, Weight: ph.Weight, Progress: ph.Progress})
		}
	}
	ms, err := repository.ListMilestones(ctx, s.DB, p.ID, in.ClientVisible)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		pm := pdf.Milestone{Title: m.Title, TargetDate: m.TargetDate.Format("2 Jan 2006"), Status: m.Status}
		if m.ActualCompletionDate != nil {
			pm.ActualDate = m.ActualCompletionDate.Format("2 Jan 2006")
		}
		d.Milestones = append(d.Milestones, pm)
	}
	tasks, err := repository.ListProjectTasks(ctx, s.DB, p.ID)
	if err != nil {
		return nil, err
	}
	today := s.today()
	for _, t := range tasks {
		if in.ClientVisible && !t.ClientVisible {
			continue
		}
		switch {
		case t.Status == models.TaskCompleted && t.ActualCompletionDate != nil &&
			!t.ActualCompletionDate.Before(in.PeriodStart) && !t.ActualCompletionDate.After(in.PeriodEnd):
			d.Completed = append(d.Completed, pdf.Activity{Title: t.Title, Phase: t.PhaseName, Date: t.ActualCompletionDate.Format("2 Jan 2006")})
		case t.Active() && !t.StartDate.After(in.PeriodEnd.AddDays(30)):
			d.Outstanding = append(d.Outstanding, pdf.Activity{Title: t.Title, Phase: t.PhaseName, Date: t.DueDate.Format("2 Jan 2006"),
				Progress: t.CompletionPct, Overdue: t.DueDate.Before(today)})
		}
	}
	ups, err := repository.ListUpdates(ctx, s.DB, p.ID, in.ClientVisible)
	if err != nil {
		return nil, err
	}
	for _, u := range ups {
		if u.Status != "PUBLISHED" || u.PeriodEnd.Before(in.PeriodStart) || u.PeriodStart.After(in.PeriodEnd) {
			continue
		}
		if u.Challenges != "" || u.CorrectiveActions != "" {
			d.Challenges = append(d.Challenges, pdf.Challenge{Period: u.Title + " (" + u.PeriodStart.Format("2 Jan") + " – " + u.PeriodEnd.Format("2 Jan 2006") + ")",
				Challenges: u.Challenges, Corrective: u.CorrectiveActions})
		}
	}
	// Photographs uploaded within the period (client-visible only for client reports).
	since := in.PeriodStart.Time
	until := in.PeriodEnd.AddDays(1).Time
	f := repository.DocumentFilter{ProjectID: p.ID, ImagesOnly: true, Since: &since, Until: &until, ExcludeExpenseDocs: true}
	if in.ClientVisible {
		v := true
		f.ClientVisible = &v
	}
	photos, err := repository.ListDocuments(ctx, s.DB, f)
	if err != nil {
		return nil, err
	}
	for _, ph := range photos {
		if len(d.Photos) >= maxReportPhotos {
			break
		}
		typ := map[string]string{"image/jpeg": "JPG", "image/png": "PNG"}[ph.ContentType]
		if typ == "" || ph.SizeBytes > 8*1024*1024 {
			continue
		}
		rc, err := s.Store.Get(ctx, ph.StorageKey)
		if err != nil {
			s.Log.WarnContext(ctx, "report photo fetch failed", "doc", ph.ID, "err", err)
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, 8*1024*1024))
		rc.Close()
		if err != nil {
			continue
		}
		d.Photos = append(d.Photos, pdf.Photo{Caption: ph.Title, Data: data, Type: typ})
	}
	if in.IncludeBudget && !in.ClientVisible {
		sum, err := (&ExpenseService{s.Deps}).summary(ctx, s.DB, p)
		if err != nil {
			return nil, err
		}
		d.Budget = &pdf.Budget{Currency: sum.Currency, Approved: sum.ApprovedBudget, Spent: sum.Spent, Remaining: sum.Remaining, Utilization: sum.Utilization}
	}
	return d, nil
}

func (s *ReportService) Generate(ctx context.Context, actor models.Actor, projectID uuid.UUID, in ReportInput) (*models.Report, error) {
	if _, err := requireManage(ctx, s.DB, actor, projectID); err != nil {
		return nil, err
	}
	in.Title = strings.TrimSpace(in.Title)
	v := httpx.NewValidator()
	v.Check(!in.PeriodStart.IsZero(), "period_start", "is required")
	v.Check(!in.PeriodEnd.IsZero(), "period_end", "is required")
	if !in.PeriodStart.IsZero() && !in.PeriodEnd.IsZero() {
		v.Check(!in.PeriodEnd.Before(in.PeriodStart), "period_end", "must be on or after the period start")
	}
	v.MaxLen("title", in.Title, 300)
	if err := v.Err(); err != nil {
		return nil, err
	}
	p, err := repository.ProjectByID(ctx, s.DB, projectID)
	if err != nil {
		return nil, err
	}
	if in.Title == "" {
		in.Title = fmt.Sprintf("Progress Report — %s", in.PeriodEnd.Format("January 2006"))
	}
	data, err := s.buildData(ctx, actor, p, in)
	if err != nil {
		return nil, err
	}
	pdfBytes, err := pdf.Render(*data)
	if err != nil {
		return nil, fmt.Errorf("render report: %w", err)
	}
	key := fmt.Sprintf("projects/%s/reports/%s.pdf", projectID, uuid.New())
	if err := s.Store.Put(ctx, key, bytes.NewReader(pdfBytes), int64(len(pdfBytes)), "application/pdf"); err != nil {
		return nil, err
	}
	r := &models.Report{ProjectID: projectID, Title: in.Title, PeriodStart: in.PeriodStart, PeriodEnd: in.PeriodEnd, StorageKey: key,
		SizeBytes: int64(len(pdfBytes)), ClientVisible: in.ClientVisible, GeneratedBy: actor.ID, GeneratedByName: actor.Name}
	if in.ClientVisible {
		now := s.now()
		r.PublishedAt = &now
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := repository.InsertReport(ctx, tx, r); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "report.generated", EntityType: "report", EntityID: &r.ID, ProjectID: &projectID,
			After: map[string]any{"title": r.Title, "period_start": r.PeriodStart, "period_end": r.PeriodEnd, "client_visible": r.ClientVisible, "progress": data.PublishedProgress}}); err != nil {
			return err
		}
		if r.ClientVisible {
			return enqueue(ctx, tx, EvtReportPublished, "report", &r.ID, &projectID, map[string]any{"title": r.Title})
		}
		return nil
	})
	if err != nil {
		_ = s.Store.Delete(ctx, key)
		return nil, err
	}
	return r, nil
}

func (s *ReportService) List(ctx context.Context, actor models.Actor, projectID *uuid.UUID) ([]models.Report, error) {
	if projectID != nil {
		if _, err := requireView(ctx, s.DB, actor, *projectID); err != nil {
			return nil, err
		}
		return repository.ListReports(ctx, s.DB, projectID, false, nil, actor.ID)
	}
	var vis func(string) string
	if !actor.IsAdmin() {
		vis = func(param string) string { return visibleProjectsSQL(actor, param) }
	}
	return repository.ListReports(ctx, s.DB, nil, false, vis, actor.ID)
}

func (s *ReportService) SetVisibility(ctx context.Context, actor models.Actor, id uuid.UUID, visible bool) (*models.Report, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		r, err := repository.ReportByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Report")
		}
		if _, err := requireManage(ctx, tx, actor, r.ProjectID); err != nil {
			return err
		}
		if r.ClientVisible == visible {
			return nil
		}
		var at *time.Time
		if visible {
			now := s.now()
			at = &now
		}
		if err := repository.SetReportVisibility(ctx, tx, id, visible, at); err != nil {
			return err
		}
		action := map[bool]string{true: "report.published", false: "report.unpublished"}[visible]
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "report", EntityID: &id, ProjectID: &r.ProjectID}); err != nil {
			return err
		}
		if visible {
			return enqueue(ctx, tx, EvtReportPublished, "report", &id, &r.ProjectID, map[string]any{"title": r.Title})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return repository.ReportByID(ctx, s.DB, id)
}

func (s *ReportService) DownloadURL(ctx context.Context, actor models.Actor, id uuid.UUID) (string, error) {
	r, err := repository.ReportByID(ctx, s.DB, id)
	if err != nil {
		return "", httpx.NotFound("Report")
	}
	if _, err := requireView(ctx, s.DB, actor, r.ProjectID); err != nil {
		return "", httpx.NotFound("Report")
	}
	return s.Store.PresignGet(ctx, r.StorageKey, 5*time.Minute, safeFilename(r.Title)+".pdf", false)
}
