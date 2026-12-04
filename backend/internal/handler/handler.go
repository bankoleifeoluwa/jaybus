// Package handler maps HTTP requests to service calls. No business logic lives here.
package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/config"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/middleware"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/security"
	"github.com/company/projectsystem/internal/service"
)

type Handler struct {
	Svc *service.Services
	Cfg *config.Config
}

func actor(r *http.Request) models.Actor {
	a, _ := middleware.ActorFrom(r.Context())
	return a
}

// wrap adapts handlers that return errors.
type fn func(w http.ResponseWriter, r *http.Request) error

func (f fn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := f(w, r); err != nil {
		httpx.WriteError(w, r, err)
	}
}

func H(f func(w http.ResponseWriter, r *http.Request) error) http.Handler { return fn(f) }

func qBool(r *http.Request, k string) *bool {
	v := r.URL.Query().Get(k)
	if v == "" {
		return nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return nil
	}
	return &b
}

func qDate(r *http.Request, k string) (*models.Date, error) {
	v := r.URL.Query().Get(k)
	if v == "" {
		return nil, nil
	}
	d, err := models.ParseDate(v)
	if err != nil {
		return nil, httpx.BadRequest(k + " must be YYYY-MM-DD")
	}
	return &d, nil
}

func qList(r *http.Request, k string) []string {
	var out []string
	for _, v := range r.URL.Query()[k] {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Health & public settings
// ---------------------------------------------------------------------------

func (h *Handler) Healthz(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, map[string]string{"status": "ok"})
}

func (h *Handler) Readyz(w http.ResponseWriter, r *http.Request) {
	if err := h.Svc.Deps.DB.Ping(r.Context()); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"code": "DB_UNAVAILABLE", "message": "database unavailable"}})
		return
	}
	if err := h.Svc.Deps.Store.Ping(r.Context()); err != nil {
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]any{"error": map[string]string{"code": "STORAGE_UNAVAILABLE", "message": "object storage unavailable"}})
		return
	}
	httpx.OK(w, map[string]string{"status": "ready"})
}

func (h *Handler) PublicSettings(w http.ResponseWriter, r *http.Request) error {
	s, err := h.Svc.Settings.Public(r.Context())
	if err != nil {
		return err
	}
	httpx.OK(w, s)
	return nil
}

// ---------------------------------------------------------------------------
// Auth
// ---------------------------------------------------------------------------

func (h *Handler) setSessionCookies(w http.ResponseWriter, token string) error {
	csrf, err := security.NewToken()
	if err != nil {
		return err
	}
	maxAge := int(h.Cfg.EmployeeMaxTTL.Seconds())
	http.SetCookie(w, &http.Cookie{Name: middleware.SessionCookie, Value: token, Path: "/api", HttpOnly: true, Secure: h.Cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
	http.SetCookie(w, &http.Cookie{Name: middleware.CSRFCookie, Value: csrf, Path: "/", HttpOnly: false, Secure: h.Cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge})
	return nil
}

func (h *Handler) clearSessionCookies(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: middleware.SessionCookie, Value: "", Path: "/api", HttpOnly: true, Secure: h.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: middleware.CSRFCookie, Value: "", Path: "/", Secure: h.Cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	res, err := h.Svc.Auth.Login(r.Context(), in.Email, in.Password, middleware.IPFrom(r.Context()), r.UserAgent())
	if err != nil {
		return err
	}
	if err := h.setSessionCookies(w, res.SessionToken); err != nil {
		return err
	}
	httpx.OK(w, res.User)
	return nil
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(middleware.SessionCookie); err == nil {
		_ = h.Svc.Auth.Logout(r.Context(), c.Value)
	}
	h.clearSessionCookies(w)
	httpx.NoContent(w)
	return nil
}

// Refresh validates the session (sliding its idle expiry) and rotates the CSRF token.
func (h *Handler) Refresh(w http.ResponseWriter, r *http.Request) error {
	c, err := r.Cookie(middleware.SessionCookie)
	if err != nil {
		return httpx.ErrUnauthorized
	}
	u, err := h.Svc.Auth.Authenticate(r.Context(), c.Value)
	if err != nil {
		return err
	}
	if err := h.setSessionCookies(w, c.Value); err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) error {
	u, err := h.Svc.Users.Get(r.Context(), actor(r), actor(r).ID)
	if err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, _ := r.Cookie(middleware.SessionCookie)
	tok := ""
	if c != nil {
		tok = c.Value
	}
	if err := h.Svc.Auth.ChangePassword(r.Context(), actor(r), in.Current, in.New, tok); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ---------------------------------------------------------------------------
// Users & clients
// ---------------------------------------------------------------------------

func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) error {
	p := httpx.ParsePage(r)
	users, total, err := h.Svc.Users.List(r.Context(), actor(r), repository.UserFilter{Role: r.URL.Query().Get("role"), Active: qBool(r, "active"),
		Search: r.URL.Query().Get("search"), Limit: p.Size, Offset: p.Offset()})
	if err != nil {
		return err
	}
	httpx.List(w, users, p, total)
	return nil
}

func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) error {
	var in service.UserInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := h.Svc.Users.Create(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	httpx.Created(w, u)
	return nil
}

func (h *Handler) GetUser(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	u, err := h.Svc.Users.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

func (h *Handler) UpdateUser(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.UserInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := h.Svc.Users.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, u)
	return nil
}

func (h *Handler) ListClients(w http.ResponseWriter, r *http.Request) error {
	p := httpx.ParsePage(r)
	cs, total, err := h.Svc.Clients.List(r.Context(), actor(r), r.URL.Query().Get("search"), qBool(r, "active"), p)
	if err != nil {
		return err
	}
	httpx.List(w, cs, p, total)
	return nil
}

func (h *Handler) CreateClient(w http.ResponseWriter, r *http.Request) error {
	var in service.ClientInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := h.Svc.Clients.Create(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	httpx.Created(w, c)
	return nil
}

func (h *Handler) GetClient(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	c, err := h.Svc.Clients.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, c)
	return nil
}

func (h *Handler) UpdateClient(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ClientInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := h.Svc.Clients.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, c)
	return nil
}

func (h *Handler) ClientProjects(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	if _, err := h.Svc.Clients.Get(r.Context(), actor(r), id); err != nil {
		return err
	}
	items, total, err := h.Svc.Projects.List(r.Context(), actor(r), repository.ProjectFilter{ClientID: &id, IncludeArchived: true})
	if err != nil {
		return err
	}
	httpx.List(w, items, httpx.Page{Page: 1, Size: total}, total)
	return nil
}

// ---------------------------------------------------------------------------
// Settings, audit, notifications, dashboard, calendar
// ---------------------------------------------------------------------------

func (h *Handler) GetSettings(w http.ResponseWriter, r *http.Request) error {
	s, err := h.Svc.Settings.Get(r.Context())
	if err != nil {
		return err
	}
	httpx.OK(w, s)
	return nil
}

func (h *Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) error {
	var in map[string]json.RawMessage
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	s, err := h.Svc.Settings.Update(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	httpx.OK(w, s)
	return nil
}

func (h *Handler) AuditLogs(w http.ResponseWriter, r *http.Request) error {
	p := httpx.ParsePage(r)
	logs, total, err := h.Svc.Audit.List(r.Context(), actor(r), r.URL.Query().Get("entity_type"), p)
	if err != nil {
		return err
	}
	httpx.List(w, logs, p, total)
	return nil
}

func (h *Handler) Notifications(w http.ResponseWriter, r *http.Request) error {
	p := httpx.ParsePage(r)
	unread := qBool(r, "unread")
	items, total, unreadCount, err := h.Svc.Notifications.List(r.Context(), actor(r), unread != nil && *unread, p)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": items, "meta": map[string]any{"page": p.Page, "page_size": p.Size, "total": total, "unread": unreadCount}})
	return nil
}

func (h *Handler) MarkNotificationRead(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Svc.Notifications.MarkRead(r.Context(), actor(r), id); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) MarkAllNotificationsRead(w http.ResponseWriter, r *http.Request) error {
	if err := h.Svc.Notifications.MarkAllRead(r.Context(), actor(r)); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) NotificationPreferences(w http.ResponseWriter, r *http.Request) error {
	p, err := h.Svc.Notifications.Preferences(r.Context(), actor(r))
	if err != nil {
		return err
	}
	httpx.OK(w, p)
	return nil
}

func (h *Handler) SetNotificationPreferences(w http.ResponseWriter, r *http.Request) error {
	var in []repository.NotificationPreference
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	p, err := h.Svc.Notifications.SetPreferences(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	httpx.OK(w, p)
	return nil
}

func (h *Handler) Dashboard(w http.ResponseWriter, r *http.Request) error {
	f := service.DashboardFilter{Status: qList(r, "status"), Priority: r.URL.Query().Get("priority")}
	var err error
	if f.ManagerID, err = httpx.QueryUUID(r, "manager_id"); err != nil {
		return err
	}
	if f.ClientID, err = httpx.QueryUUID(r, "client_id"); err != nil {
		return err
	}
	if f.From, err = qDate(r, "from"); err != nil {
		return err
	}
	if f.To, err = qDate(r, "to"); err != nil {
		return err
	}
	d, err := h.Svc.Dashboard.Get(r.Context(), actor(r), f)
	if err != nil {
		return err
	}
	httpx.OK(w, d)
	return nil
}

func (h *Handler) Calendar(w http.ResponseWriter, r *http.Request) error {
	from, err := qDate(r, "from")
	if err != nil {
		return err
	}
	to, err := qDate(r, "to")
	if err != nil {
		return err
	}
	if from == nil || to == nil {
		now := models.DateOf(time.Now())
		f, t := models.NewDate(now.Year(), now.Month(), 1), models.NewDate(now.Year(), now.Month(), 1).AddDays(41)
		from, to = &f, &t
	}
	if to.Before(*from) || from.DaysUntil(*to) > 400 {
		return httpx.BadRequest("Invalid date range (max 400 days)")
	}
	mine := qBool(r, "mine")
	ev, err := h.Svc.Dashboard.Calendar(r.Context(), actor(r), *from, *to, mine != nil && *mine)
	if err != nil {
		return err
	}
	httpx.OK(w, ev)
	return nil
}

func parseUUIDs(ss []string) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(ss))
	for _, s := range ss {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, httpx.BadRequest("invalid id " + s)
		}
		out = append(out, id)
	}
	return out, nil
}
