package handler

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/middleware"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/service"
)

// ---- Sharing (internal) ----

func (h *Handler) ListShareLinks(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	l, err := h.Svc.Sharing.List(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, l)
	return nil
}

func (h *Handler) CreateShareLink(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ShareLinkInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	l, err := h.Svc.Sharing.Create(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, l)
	return nil
}

func (h *Handler) UpdateShareLink(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ShareLinkInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	l, err := h.Svc.Sharing.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, l)
	return nil
}

func (h *Handler) RevokeShareLink(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Svc.Sharing.Revoke(r.Context(), actor(r), id); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) RegenerateShareLink(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	l, err := h.Svc.Sharing.Regenerate(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, l)
	return nil
}

func (h *Handler) ShareLinkAccessLogs(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	l, err := h.Svc.Sharing.AccessLogs(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, l)
	return nil
}

// ---- Documents ----

func optUUID(r *http.Request, k string) (*uuid.UUID, error) {
	v := r.FormValue(k)
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, httpx.Unprocessable("VALIDATION_FAILED", "Invalid identifier", map[string]any{k: "must be a UUID"})
	}
	return &id, nil
}

func (h *Handler) UploadDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, h.Cfg.MaxUploadBytes+1<<20)
	// Up to 8 MiB is held in memory; larger files spill to temporary files that are removed afterwards.
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return httpx.NewError(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "File exceeds the maximum upload size")
		}
		return httpx.BadRequest("Expected multipart/form-data")
	}
	defer r.MultipartForm.RemoveAll() //nolint:errcheck
	file, header, err := r.FormFile("file")
	if err != nil {
		return httpx.Unprocessable("VALIDATION_FAILED", "A file is required", map[string]any{"file": "is required"})
	}
	defer file.Close()
	in := service.UploadInput{ProjectID: id, Category: r.FormValue("category"), Title: r.FormValue("title"), Description: r.FormValue("description"),
		ClientVisible: r.FormValue("client_visible") == "true", Filename: header.Filename, Size: header.Size, Body: file}
	if in.PhaseID, err = optUUID(r, "phase_id"); err != nil {
		return err
	}
	if in.TaskID, err = optUUID(r, "task_id"); err != nil {
		return err
	}
	if in.MilestoneID, err = optUUID(r, "milestone_id"); err != nil {
		return err
	}
	if in.ExpenseID, err = optUUID(r, "expense_id"); err != nil {
		return err
	}
	d, err := h.Svc.Documents.Upload(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	httpx.Created(w, d)
	return nil
}

func (h *Handler) ListDocuments(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	f := repository.DocumentFilter{ProjectID: id, Category: r.URL.Query().Get("category"), ClientVisible: qBool(r, "client_visible")}
	if f.TaskID, err = httpx.QueryUUID(r, "task_id"); err != nil {
		return err
	}
	if f.MilestoneID, err = httpx.QueryUUID(r, "milestone_id"); err != nil {
		return err
	}
	if f.ExpenseID, err = httpx.QueryUUID(r, "expense_id"); err != nil {
		return err
	}
	if f.PhaseID, err = httpx.QueryUUID(r, "phase_id"); err != nil {
		return err
	}
	if v := qBool(r, "images"); v != nil {
		f.ImagesOnly, f.ExcludeImages = *v, !*v
	}
	docs, err := h.Svc.Documents.List(r.Context(), actor(r), f)
	if err != nil {
		return err
	}
	httpx.OK(w, docs)
	return nil
}

func (h *Handler) UpdateDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.DocumentUpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	d, err := h.Svc.Documents.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, d)
	return nil
}

func (h *Handler) DeleteDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Svc.Documents.Delete(r.Context(), actor(r), id); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) DownloadDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	inline := qBool(r, "inline")
	u, err := h.Svc.Documents.DownloadURL(r.Context(), actor(r), id, inline != nil && *inline)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"url": u, "expires_in": 300})
	return nil
}

// ---- Updates ----

func (h *Handler) ListUpdates(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	u, err := h.Svc.Updates.List(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

func (h *Handler) CreateUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := h.Svc.Updates.Create(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, u)
	return nil
}

func (h *Handler) EditUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.UpdateInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := h.Svc.Updates.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

func (h *Handler) PublishUpdate(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	u, err := h.Svc.Updates.Publish(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

// ---- Reports ----

func (h *Handler) ListProjectReports(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	rs, err := h.Svc.Reports.List(r.Context(), actor(r), &id)
	if err != nil {
		return err
	}
	httpx.OK(w, rs)
	return nil
}

func (h *Handler) ListAllReports(w http.ResponseWriter, r *http.Request) error {
	rs, err := h.Svc.Reports.List(r.Context(), actor(r), nil)
	if err != nil {
		return err
	}
	httpx.OK(w, rs)
	return nil
}

func (h *Handler) GenerateReport(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ReportInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	rep, err := h.Svc.Reports.Generate(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, rep)
	return nil
}

func (h *Handler) UpdateReport(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		ClientVisible bool `json:"client_visible"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	rep, err := h.Svc.Reports.SetVisibility(r.Context(), actor(r), id, in.ClientVisible)
	if err != nil {
		return err
	}
	httpx.OK(w, rep)
	return nil
}

func (h *Handler) DownloadReport(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	u, err := h.Svc.Reports.DownloadURL(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"url": u, "expires_in": 300})
	return nil
}

// ---- Expenses ----

func (h *Handler) GetBudget(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	sum, ex, err := h.Svc.Expenses.Budget(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"summary": sum, "expenses": ex})
	return nil
}

func (h *Handler) CreateExpense(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ExpenseInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	e, err := h.Svc.Expenses.Create(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, e)
	return nil
}

func (h *Handler) VoidExpense(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	e, err := h.Svc.Expenses.Void(r.Context(), actor(r), id, in.Reason)
	if err != nil {
		return err
	}
	httpx.OK(w, e)
	return nil
}

// ---------------------------------------------------------------------------
// Client portal
// ---------------------------------------------------------------------------

func portal(r *http.Request) *service.PortalContext {
	p, _ := middleware.PortalFrom(r.Context())
	return p
}

func (h *Handler) PortalExchange(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	res, err := h.Svc.Portal.Exchange(r.Context(), in.Token, in.Password, middleware.IPFrom(r.Context()), r.UserAgent())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: middleware.PortalCookie, Value: res.SessionToken, Path: "/api/v1/public", HttpOnly: true,
		Secure: h.Cfg.CookieSecure, SameSite: http.SameSiteStrictMode, Expires: res.ExpiresAt})
	httpx.OK(w, map[string]any{"expires_at": res.ExpiresAt})
	return nil
}

func (h *Handler) PortalLogout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(middleware.PortalCookie); err == nil {
		_ = h.Svc.Portal.Logout(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: middleware.PortalCookie, Value: "", Path: "/api/v1/public", HttpOnly: true, Secure: h.Cfg.CookieSecure,
		SameSite: http.SameSiteStrictMode, MaxAge: -1})
	httpx.NoContent(w)
	return nil
}

func portalGet[T any](f func(r *http.Request, pc *service.PortalContext) (T, error)) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		v, err := f(r, portal(r))
		if err != nil {
			return err
		}
		httpx.OK(w, v)
		return nil
	}
}

func (h *Handler) PortalRoutes() map[string]func(w http.ResponseWriter, r *http.Request) error {
	p := h.Svc.Portal
	return map[string]func(w http.ResponseWriter, r *http.Request) error{
		"overview":   portalGet(func(r *http.Request, pc *service.PortalContext) (*service.PublicOverview, error) { return p.Overview(r.Context(), pc) }),
		"schedule":   portalGet(func(r *http.Request, pc *service.PortalContext) (*service.PublicSchedule, error) { return p.Schedule(r.Context(), pc) }),
		"milestones": portalGet(func(r *http.Request, pc *service.PortalContext) ([]service.PublicMilestone, error) { return p.Milestones(r.Context(), pc) }),
		"updates":    portalGet(func(r *http.Request, pc *service.PortalContext) ([]service.PublicUpdate, error) { return p.Updates(r.Context(), pc) }),
		"documents":  portalGet(func(r *http.Request, pc *service.PortalContext) ([]service.PublicDocument, error) { return p.Documents(r.Context(), pc) }),
		"photos":     portalGet(func(r *http.Request, pc *service.PortalContext) ([]service.PublicDocument, error) { return p.Photos(r.Context(), pc) }),
		"reports":    portalGet(func(r *http.Request, pc *service.PortalContext) ([]service.PublicReport, error) { return p.Reports(r.Context(), pc) }),
		"budget":     portalGet(func(r *http.Request, pc *service.PortalContext) (*service.PublicBudget, error) { return p.Budget(r.Context(), pc) }),
	}
}

func (h *Handler) PortalDocumentDownload(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	inline := qBool(r, "inline")
	u, err := h.Svc.Portal.DocumentURL(r.Context(), portal(r), id, inline != nil && *inline)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"url": u, "expires_in": 300})
	return nil
}

func (h *Handler) PortalReportDownload(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	u, err := h.Svc.Portal.ReportURL(r.Context(), portal(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"url": u, "expires_in": 300})
	return nil
}

func (h *Handler) PortalDecision(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.DecisionInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	m, err := h.Svc.Portal.Decide(r.Context(), portal(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, m)
	return nil
}
