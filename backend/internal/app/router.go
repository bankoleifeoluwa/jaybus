// Package app wires the HTTP router.
package app

import (
	_ "embed"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/company/projectsystem/internal/config"
	"github.com/company/projectsystem/internal/handler"
	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/middleware"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/service"
	"github.com/company/projectsystem/api"
)

// NewRouter builds the full API router.
func NewRouter(cfg *config.Config, svc *service.Services, log *slog.Logger) http.Handler {
	h := &handler.Handler{Svc: svc, Cfg: cfg}
	H := handler.H
	r := chi.NewRouter()
	trustedHops := 0
	if cfg.TrustProxy {
		trustedHops = max(1, cfg.TrustProxyHops)
	}
	r.Use(middleware.Base(log, trustedHops))
	r.Use(middleware.SecurityHeaders(cfg.CookieSecure))
	r.Use(middleware.CORS(cfg.CORSOrigins))

	orDefault := func(v, d int) int {
		if v <= 0 {
			return d
		}
		return v
	}
	apiRate, loginRate, exRate := orDefault(cfg.RateAPI, 600), orDefault(cfg.RateLogin, 10), orDefault(cfg.RateExchange, 20)
	general := middleware.NewRateLimiter(float64(apiRate), apiRate/5+1)        // per IP sustained API rate
	loginLimit := middleware.NewRateLimiter(float64(loginRate), loginRate/2+1) // brute-force protection on login
	exchangeLimit := middleware.NewRateLimiter(float64(exRate), exRate/2+1)    // brute-force protection on share tokens

	r.Get("/healthz", h.Healthz)
	r.Get("/readyz", h.Readyz)

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(general.Middleware)
		r.Get("/healthz", h.Healthz)
		r.Get("/openapi.yaml", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/yaml")
			_, _ = w.Write(api.OpenAPI)
		})
		r.Method(http.MethodGet, "/settings/public", H(h.PublicSettings))

		// ---- Authentication ----
		r.With(loginLimit.Middleware).Method(http.MethodPost, "/auth/login", H(h.Login))
		r.Method(http.MethodPost, "/auth/logout", H(h.Logout))
		r.With(middleware.CSRF).Method(http.MethodPost, "/auth/refresh", H(h.Refresh))

		// ---- Client portal (separate auth) ----
		r.Route("/public", func(r chi.Router) {
			r.With(exchangeLimit.Middleware).Method(http.MethodPost, "/access/exchange", H(h.PortalExchange))
			r.Method(http.MethodPost, "/access/logout", H(h.PortalLogout))
			r.Group(func(r chi.Router) {
				r.Use(middleware.RequirePortal(svc.Portal))
				for name, f := range h.PortalRoutes() {
					r.Method(http.MethodGet, "/project/"+name, H(f))
				}
				r.Method(http.MethodGet, "/project/documents/{id}/download", H(h.PortalDocumentDownload))
				r.Method(http.MethodGet, "/project/reports/{id}/download", H(h.PortalReportDownload))
				r.Method(http.MethodPost, "/project/milestones/{id}/decision", H(h.PortalDecision))
			})
		})

		// ---- Internal (employee) API ----
		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireAuth(svc.Auth))
			r.Use(middleware.CSRF)

			r.Method(http.MethodGet, "/users/me", H(h.Me))
			r.Method(http.MethodPost, "/users/me/password", H(h.ChangePassword))
			r.Method(http.MethodGet, "/users", H(h.ListUsers))
			r.Method(http.MethodPost, "/users", H(h.CreateUser))
			r.Method(http.MethodGet, "/users/{id}", H(h.GetUser))
			r.Method(http.MethodPatch, "/users/{id}", H(h.UpdateUser))

			r.Method(http.MethodGet, "/clients", H(h.ListClients))
			r.Method(http.MethodPost, "/clients", H(h.CreateClient))
			r.Method(http.MethodGet, "/clients/{id}", H(h.GetClient))
			r.Method(http.MethodPatch, "/clients/{id}", H(h.UpdateClient))
			r.Method(http.MethodGet, "/clients/{id}/projects", H(h.ClientProjects))

			r.Method(http.MethodGet, "/projects", H(h.ListProjects))
			r.Method(http.MethodPost, "/projects", H(h.CreateProject))
			r.Route("/projects/{id}", func(r chi.Router) {
				r.Method(http.MethodGet, "/", H(h.GetProject))
				r.Method(http.MethodPatch, "/", H(h.UpdateProject))
				r.Method(http.MethodPost, "/archive", H(h.Archive(true)))
				r.Method(http.MethodPost, "/unarchive", H(h.Archive(false)))
				r.Method(http.MethodGet, "/overview", H(h.ProjectOverview))
				r.Method(http.MethodGet, "/activity", H(h.ProjectActivity))
				r.Method(http.MethodGet, "/members", H(h.ListMembers))
				r.Method(http.MethodPut, "/members/{userId}", H(h.PutMember))
				r.Method(http.MethodDelete, "/members/{userId}", H(h.DeleteMember))
				r.Method(http.MethodGet, "/phases", H(h.ListPhases))
				r.Method(http.MethodPost, "/phases", H(h.CreatePhase))
				r.Method(http.MethodGet, "/tasks", H(h.ListTasks))
				r.Method(http.MethodPost, "/tasks", H(h.CreateTask))
				r.Method(http.MethodGet, "/milestones", H(h.ListMilestones))
				r.Method(http.MethodPost, "/milestones", H(h.CreateMilestone))
				r.Method(http.MethodGet, "/schedule", H(h.GetSchedule))
				r.Method(http.MethodPatch, "/schedule", H(h.PatchSchedule))
				r.Method(http.MethodGet, "/progress", H(h.GetProgress))
				r.Method(http.MethodGet, "/progress-adjustments", H(h.ListAdjustments))
				r.Method(http.MethodPost, "/progress-adjustments", H(h.CreateAdjustment))
				r.Method(http.MethodGet, "/baseline", H(h.GetBaseline))
				r.Method(http.MethodPost, "/baseline", H(h.CreateBaseline))
				r.Method(http.MethodGet, "/baselines", H(h.ListBaselines))
				r.Method(http.MethodGet, "/share-links", H(h.ListShareLinks))
				r.Method(http.MethodPost, "/share-links", H(h.CreateShareLink))
				r.Method(http.MethodGet, "/documents", H(h.ListDocuments))
				r.Method(http.MethodPost, "/documents", H(h.UploadDocument))
				r.Method(http.MethodGet, "/updates", H(h.ListUpdates))
				r.Method(http.MethodPost, "/updates", H(h.CreateUpdate))
				r.Method(http.MethodGet, "/reports", H(h.ListProjectReports))
				r.Method(http.MethodPost, "/reports", H(h.GenerateReport))
				r.Method(http.MethodGet, "/budget", H(h.GetBudget))
				r.Method(http.MethodGet, "/expenses", H(h.GetBudget))
				r.Method(http.MethodPost, "/expenses", H(h.CreateExpense))
			})

			r.Method(http.MethodPatch, "/phases/{id}", H(h.UpdatePhase))
			r.Method(http.MethodDelete, "/phases/{id}", H(h.DeletePhase))

			r.Method(http.MethodGet, "/tasks/mine", H(h.MyTasks))
			r.Method(http.MethodGet, "/tasks/{id}", H(h.GetTask))
			r.Method(http.MethodPatch, "/tasks/{id}", H(h.UpdateTask))
			r.Method(http.MethodPost, "/tasks/{id}/dependencies", H(h.AddDependency))
			r.Method(http.MethodGet, "/tasks/{id}/comments", H(h.ListComments))
			r.Method(http.MethodPost, "/tasks/{id}/comments", H(h.AddComment))
			r.Method(http.MethodDelete, "/dependencies/{id}", H(h.DeleteDependency))

			r.Method(http.MethodPatch, "/milestones/{id}", H(h.UpdateMilestone))
			r.Method(http.MethodGet, "/milestones/{id}/approvals", H(h.MilestoneApprovals))

			r.Method(http.MethodPost, "/progress-adjustments/{id}/reverse", H(h.ReverseAdjustment))

			r.Method(http.MethodPatch, "/share-links/{id}", H(h.UpdateShareLink))
			r.Method(http.MethodDelete, "/share-links/{id}", H(h.RevokeShareLink))
			r.Method(http.MethodPost, "/share-links/{id}/regenerate", H(h.RegenerateShareLink))
			r.Method(http.MethodGet, "/share-links/{id}/access-logs", H(h.ShareLinkAccessLogs))

			r.Method(http.MethodPatch, "/documents/{id}", H(h.UpdateDocument))
			r.Method(http.MethodDelete, "/documents/{id}", H(h.DeleteDocument))
			r.Method(http.MethodGet, "/documents/{id}/download", H(h.DownloadDocument))

			r.Method(http.MethodPatch, "/updates/{id}", H(h.EditUpdate))
			r.Method(http.MethodPost, "/updates/{id}/publish", H(h.PublishUpdate))

			r.Method(http.MethodGet, "/reports", H(h.ListAllReports))
			r.Method(http.MethodPatch, "/reports/{id}", H(h.UpdateReport))
			r.Method(http.MethodGet, "/reports/{id}/download", H(h.DownloadReport))

			r.Method(http.MethodPost, "/expenses/{id}/void", H(h.VoidExpense))

			r.Method(http.MethodGet, "/dashboard", H(h.Dashboard))
			r.Method(http.MethodGet, "/calendar", H(h.Calendar))

			r.Method(http.MethodGet, "/notifications", H(h.Notifications))
			r.Method(http.MethodPost, "/notifications/read-all", H(h.MarkAllNotificationsRead))
			r.Method(http.MethodPost, "/notifications/{id}/read", H(h.MarkNotificationRead))
			r.Method(http.MethodGet, "/notifications/preferences", H(h.NotificationPreferences))
			r.Method(http.MethodPut, "/notifications/preferences", H(h.SetNotificationPreferences))

			r.Method(http.MethodGet, "/settings", H(h.GetSettings))
			r.Method(http.MethodPatch, "/settings", H(h.UpdateSettings))
			r.Method(http.MethodGet, "/audit-logs", H(h.AuditLogs))
			r.Method(http.MethodGet, "/meta/enums", H(func(w http.ResponseWriter, _ *http.Request) error {
				return writeEnums(w)
			}))
		})
	})
	if cfg.WebDir != "" {
		scheme := "http"
		if cfg.S3PublicUseSSL {
			scheme = "https"
		}
		filesOrigin := ""
		if cfg.S3PublicEndpoint != "" {
			filesOrigin = scheme + "://" + cfg.S3PublicEndpoint
		}
		r.NotFound(spaHandler(cfg.WebDir, filesOrigin, cfg.CookieSecure).ServeHTTP)
		r.MethodNotAllowed(spaHandler(cfg.WebDir, filesOrigin, cfg.CookieSecure).ServeHTTP)
	}
	return r
}

func writeEnums(w http.ResponseWriter) error {
	httpx.OK(w, map[string]any{
		"roles": models.Roles, "project_statuses": models.ProjectStatuses, "project_priorities": models.ProjectPriorities,
		"phase_statuses": models.PhaseStatuses, "task_statuses": models.TaskStatuses, "task_priorities": models.TaskPriorities,
		"dependency_types": models.DependencyTypes, "milestone_statuses": models.MilestoneStatuses,
		"document_categories": models.DocumentCategories, "expense_categories": models.ExpenseCategories,
		"notification_types": service.NotificationTypes,
	})
	return nil
}
