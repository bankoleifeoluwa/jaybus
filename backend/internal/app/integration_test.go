package app_test

// Integration tests run the real router against a real PostgreSQL database.
// Set TEST_DATABASE_URL (a database that may be dropped and recreated), e.g.
//   TEST_DATABASE_URL=postgres://pms:pms_dev_only@localhost:55432/pms_test?sslmode=disable go test ./...

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/company/projectsystem/internal/app"
	"github.com/company/projectsystem/internal/config"
	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/mailer"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/security"
	"github.com/company/projectsystem/internal/seed"
	"github.com/company/projectsystem/internal/service"
	"github.com/company/projectsystem/internal/storage"
	"github.com/company/projectsystem/internal/worker"
)

type env struct {
	t     *testing.T
	srv   *httptest.Server
	pool  *pgxpool.Pool
	svc   *service.Services
	store *storage.MemoryStore
	wk    *worker.Worker
	mail  *captureMailer
}

type captureMailer struct{ sent []string }

func (m *captureMailer) Send(_ context.Context, to, subject, _ string) error {
	m.sent = append(m.sent, to+"|"+subject)
	return nil
}

var _ mailer.Mailer = (*captureMailer)(nil)

func resetDB(t *testing.T, dsn string) {
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/")
	admin := *u
	admin.Path = "/postgres"
	conn, err := pgx.Connect(context.Background(), admin.String())
	if err != nil {
		t.Fatalf("connect admin db: %v", err)
	}
	defer conn.Close(context.Background())
	_, _ = conn.Exec(context.Background(), fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, name))
	if _, err := conn.Exec(context.Background(), fmt.Sprintf(`CREATE DATABASE %q`, name)); err != nil {
		t.Fatalf("create test db: %v", err)
	}
}

// setup builds the full stack on a fresh database. Email is enabled by default (a capturing mailer is injected);
// pass a mutator to change the configuration, e.g. to simulate a deployment without an SMTP server.
func setup(t *testing.T, mods ...func(*config.Config)) *env {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration tests")
	}
	resetDB(t, dsn)
	if _, err := database.Migrate(dsn, "up"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ctx := context.Background()
	pool, err := database.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Env: "test", DatabaseURL: dsn, SessionSecret: "test-secret-0123456789abcdef0123456789", PublicBaseURL: "https://projects.example.test",
		MaxUploadBytes: 5 << 20, EmployeeIdleTTL: time.Hour, EmployeeMaxTTL: 24 * time.Hour, PortalTTL: time.Hour,
		RateAPI: 100000, RateLogin: 1000, RateExchange: 1000, SMTPHost: "smtp.test.invalid"}
	for _, m := range mods {
		m(cfg)
	}
	log := slog.New(slog.NewTextHandler(testLogWriter(), &slog.HandlerOptions{Level: slog.LevelError}))
	store := storage.NewMemory()
	svc := service.New(&service.Deps{DB: pool, Cfg: cfg, Store: store, Log: log, Hasher: security.NewHasher(cfg.SessionSecret), Clock: time.Now})
	srv := httptest.NewServer(app.NewRouter(cfg, svc, log))
	mail := &captureMailer{}
	e := &env{t: t, srv: srv, pool: pool, svc: svc, store: store, mail: mail, wk: &worker.Worker{DB: pool, Svc: svc, Mailer: mail, Log: log}}
	t.Cleanup(func() { srv.Close(); pool.Close() })
	// Bootstrap admin directly (as `server create-admin` does).
	hash, _ := security.HashPassword("AdminPass123")
	if _, err := pool.Exec(ctx, `INSERT INTO users (email, full_name, password_hash, role) VALUES ('admin@test.local','Test Admin',$1,'SUPER_ADMIN')`, hash); err != nil {
		t.Fatal(err)
	}
	return e
}

// client is a cookie-aware API client that sends the CSRF header automatically.
type client struct {
	e    *env
	http *http.Client
	base *url.URL
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(e.srv.URL)
	return &client{e: e, http: &http.Client{Jar: jar}, base: u}
}

type resp struct {
	Status int
	Body   map[string]any
	Raw    []byte
}

func (r resp) data() map[string]any {
	d, _ := r.Body["data"].(map[string]any)
	return d
}

func (r resp) list() []any {
	d, _ := r.Body["data"].([]any)
	return d
}

func (r resp) errCode() string {
	if e, ok := r.Body["error"].(map[string]any); ok {
		s, _ := e["code"].(string)
		return s
	}
	return ""
}

func (c *client) csrf() string {
	for _, ck := range c.http.Jar.Cookies(c.base) {
		if ck.Name == "pms_csrf" {
			return ck.Value
		}
	}
	return ""
}

func (c *client) req(method, path string, body any, headers ...string) resp {
	c.e.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	if t := c.csrf(); t != "" {
		req.Header.Set("X-CSRF-Token", t)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{Status: res.StatusCode, Raw: raw}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

func (c *client) must(status int, method, path string, body any) resp {
	c.e.t.Helper()
	r := c.req(method, path, body)
	if r.Status != status {
		c.e.t.Fatalf("%s %s: expected %d, got %d: %s", method, path, status, r.Status, string(r.Raw))
	}
	return r
}

func (c *client) upload(path string, fields map[string]string, filename string, content []byte) resp {
	c.e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(content)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, c.e.srv.URL+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", c.csrf())
	res, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	out := resp{Status: res.StatusCode, Raw: raw}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

func (e *env) login(email, password string) *client {
	c := e.client()
	c.must(200, "POST", "/api/v1/auth/login", map[string]string{"email": email, "password": password})
	return c
}

func str(m map[string]any, k string) string { s, _ := m[k].(string); return s }
func num(m map[string]any, k string) float64 { f, _ := m[k].(float64); return f }

var pngBytes = func() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := 0; x < 40; x++ {
		for y := 0; y < 30; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 6), G: 120, B: uint8(y * 8), A: 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}()
var pdfBytes = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")

// world creates users, a client and a project managed by pm, with staff as member.
type world struct {
	admin, pm, pm2, staff, staff2 *client
	pmID, staffID, staff2ID       string
	clientID, projectID           string
}

func (e *env) world() *world {
	w := &world{admin: e.login("admin@test.local", "AdminPass123")}
	mk := func(email, role string) string {
		r := w.admin.must(201, "POST", "/api/v1/users", map[string]any{"email": email, "full_name": strings.Split(email, "@")[0], "role": role, "password": "UserPass1234"})
		return str(r.data(), "id")
	}
	w.pmID = mk("pm@test.local", "PROJECT_MANAGER")
	mk("pm2@test.local", "PROJECT_MANAGER")
	w.staffID = mk("staff@test.local", "STAFF")
	w.staff2ID = mk("staff2@test.local", "STAFF")
	w.pm = e.login("pm@test.local", "UserPass1234")
	w.pm2 = e.login("pm2@test.local", "UserPass1234")
	w.staff = e.login("staff@test.local", "UserPass1234")
	w.staff2 = e.login("staff2@test.local", "UserPass1234")
	w.clientID = str(w.admin.must(201, "POST", "/api/v1/clients", map[string]any{"name": "Acme Water", "contacts": []map[string]any{{"name": "Ops Desk", "email": "ops@acme.example"}}}).data(), "id")
	pr := w.admin.must(201, "POST", "/api/v1/projects", map[string]any{"name": "Pump Station", "client_id": w.clientID, "manager_id": w.pmID,
		"start_date": "2026-01-05", "planned_end_date": "2026-06-30", "status": "ACTIVE", "budget": 100000, "currency": "USD"})
	w.projectID = str(pr.data(), "id")
	return w
}

// newPhase creates a phase together with its first task (every phase must have at least one task) and returns
// the phase id and the first task's id.
func newPhase(c *client, projectID, name string, weight float64, first map[string]any) (phaseID, firstTaskID string) {
	body := map[string]any{"name": name, "first_task": first}
	if weight > 0 {
		body["weight"] = weight
	}
	r := c.must(201, "POST", "/api/v1/projects/"+projectID+"/phases", body)
	ft, _ := r.data()["first_task"].(map[string]any)
	return str(r.data(), "id"), str(ft, "id")
}

// ---------------------------------------------------------------------------

func TestAuthentication(t *testing.T) {
	e := setup(t)
	c := e.client()
	if r := c.req("GET", "/api/v1/users/me", nil); r.Status != 401 {
		t.Fatalf("expected 401 without session, got %d", r.Status)
	}
	if r := c.req("POST", "/api/v1/auth/login", map[string]string{"email": "admin@test.local", "password": "wrong"}); r.Status != 401 || r.errCode() != "INVALID_CREDENTIALS" {
		t.Fatalf("bad password: %d %s", r.Status, r.Raw)
	}
	r := c.must(200, "POST", "/api/v1/auth/login", map[string]string{"email": "ADMIN@test.local", "password": "AdminPass123"})
	if _, leaked := r.data()["password_hash"]; leaked {
		t.Fatal("password hash must never be returned")
	}
	me := c.must(200, "GET", "/api/v1/users/me", nil)
	if str(me.data(), "role") != "SUPER_ADMIN" {
		t.Fatal("expected admin role")
	}
	// CSRF: mutating request without the header is rejected.
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/clients", strings.NewReader(`{"name":"X"}`))
	res, _ := c.http.Do(req)
	if res.StatusCode != 403 {
		t.Fatalf("expected CSRF rejection, got %d", res.StatusCode)
	}
	c.must(200, "POST", "/api/v1/auth/refresh", nil)
	// Session token is stored hashed only.
	var raw string
	for _, ck := range c.http.Jar.Cookies(c.base) {
		if ck.Name == "pms_session" {
			raw = ck.Value
		}
	}
	if raw == "" {
		// cookie path is /api; read via a URL under /api
		u, _ := url.Parse(e.srv.URL + "/api/v1/")
		for _, ck := range c.http.Jar.Cookies(u) {
			if ck.Name == "pms_session" {
				raw = ck.Value
			}
		}
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM employee_sessions WHERE token_hash::text LIKE '%'||$1||'%'`, raw).Scan(&n)
	if raw == "" || n != 0 {
		t.Fatalf("raw session token must not be stored (raw=%q n=%d)", raw, n)
	}
	c.must(204, "POST", "/api/v1/auth/logout", nil)
	if r := c.req("GET", "/api/v1/users/me", nil); r.Status != 401 {
		t.Fatalf("expected 401 after logout, got %d", r.Status)
	}
	// Deactivated users lose access immediately.
	w := e.world()
	w.admin.must(200, "PATCH", "/api/v1/users/"+w.staffID, map[string]any{"is_active": false})
	if r := w.staff.req("GET", "/api/v1/users/me", nil); r.Status != 401 {
		t.Fatalf("deactivated user should be logged out, got %d", r.Status)
	}
}

func TestRolePermissions(t *testing.T) {
	e := setup(t)
	w := e.world()
	// Staff cannot create projects, clients or users.
	if r := w.staff.req("POST", "/api/v1/projects", map[string]any{"name": "X", "client_id": w.clientID, "start_date": "2026-01-01", "planned_end_date": "2026-02-01"}); r.Status != 403 {
		t.Fatalf("staff create project: %d", r.Status)
	}
	if r := w.staff.req("POST", "/api/v1/clients", map[string]any{"name": "Y"}); r.Status != 403 {
		t.Fatalf("staff create client: %d", r.Status)
	}
	if r := w.pm.req("POST", "/api/v1/users", map[string]any{"email": "z@test.local", "full_name": "Z", "role": "STAFF", "password": "UserPass1234"}); r.Status != 403 {
		t.Fatalf("pm create user: %d", r.Status)
	}
	// Staff who is not a member cannot see the project at all (404, not 403).
	if r := w.staff.req("GET", "/api/v1/projects/"+w.projectID, nil); r.Status != 404 {
		t.Fatalf("non-member staff should get 404, got %d", r.Status)
	}
	// Another PM cannot manage this project.
	if r := w.pm2.req("POST", "/api/v1/projects/"+w.projectID+"/phases", map[string]any{"name": "P"}); r.Status != 404 {
		t.Fatalf("other pm: %d", r.Status)
	}
	_, tid := newPhase(w.pm, w.projectID, "Build", 1, map[string]any{"title": "Dig", "assignee_id": w.staffID, "start_date": "2026-01-05", "due_date": "2026-01-20", "weight": 5})
	// Assignee may update status/progress only.
	w.staff.must(200, "PATCH", "/api/v1/tasks/"+tid, map[string]any{"completion_pct": 40})
	if r := w.staff.req("PATCH", "/api/v1/tasks/"+tid, map[string]any{"weight": 50}); r.Status != 403 {
		t.Fatalf("staff changing weight: %d", r.Status)
	}
	if r := w.staff.req("PATCH", "/api/v1/tasks/"+tid, map[string]any{"due_date": "2026-03-01"}); r.Status != 403 {
		t.Fatalf("staff changing schedule: %d", r.Status)
	}
	if r := w.staff.req("PATCH", "/api/v1/tasks/"+tid, map[string]any{"status": "CANCELLED"}); r.Status != 403 {
		t.Fatalf("staff cancelling: %d", r.Status)
	}
	// A different staff member cannot update someone else's task.
	w.pm.must(200, "PUT", "/api/v1/projects/"+w.projectID+"/members/"+w.staff2ID, map[string]any{})
	if r := w.staff2.req("PATCH", "/api/v1/tasks/"+tid, map[string]any{"completion_pct": 90}); r.Status != 403 {
		t.Fatalf("other staff updating task: %d", r.Status)
	}
	// Staff cannot see financial data.
	pr := w.staff.must(200, "GET", "/api/v1/projects/"+w.projectID, nil).data()["project"].(map[string]any)
	if num(pr, "budget") != 0 {
		t.Fatal("staff must not see the budget")
	}
	if r := w.staff.req("GET", "/api/v1/projects/"+w.projectID+"/budget", nil); r.Status != 403 {
		t.Fatalf("staff budget access: %d", r.Status)
	}
	if r := w.staff.req("POST", "/api/v1/projects/"+w.projectID+"/progress-adjustments", map[string]any{"adjustment": 5, "reason": "I think so really"}); r.Status != 403 {
		t.Fatalf("staff adjustment: %d", r.Status)
	}
	if r := w.staff.req("POST", "/api/v1/projects/"+w.projectID+"/share-links", map[string]any{}); r.Status != 403 {
		t.Fatalf("staff share link: %d", r.Status)
	}
	if r := w.pm.req("GET", "/api/v1/audit-logs", nil); r.Status != 403 {
		t.Fatalf("pm audit log: %d", r.Status)
	}
}

func TestProgressEngineAndAdjustments(t *testing.T) {
	e := setup(t)
	w := e.world()
	base := "/api/v1/projects/" + w.projectID
	ph, _ := newPhase(w.pm, w.projectID, "Main", 100, map[string]any{"title": "Site inspection", "weight": 20, "completion_pct": 100, "start_date": "2026-01-05", "due_date": "2026-02-05", "assignee_id": w.staffID})
	mk := func(title string, weight float64, pct int) string {
		return str(w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": ph, "title": title, "weight": weight, "completion_pct": pct,
			"start_date": "2026-01-05", "due_date": "2026-02-05", "assignee_id": w.staffID}).data(), "id")
	}
	mk("Procurement", 30, 100)
	delivery := mk("Equipment delivery", 20, 50)
	install := mk("Installation", 20, 0)
	mk("Commissioning", 10, 0)
	prog := w.pm.must(200, "GET", base+"/progress", nil).data()
	if num(prog, "calculated_progress") != 60 || num(prog, "published_progress") != 60 {
		t.Fatalf("expected 60%%, got %+v", prog)
	}
	// Adjustment +5 → 65 published, calculated untouched.
	w.pm.must(201, "POST", base+"/progress-adjustments", map[string]any{"adjustment": 5, "reason": "Commissioning prep done off-system"})
	prog = w.pm.must(200, "GET", base+"/progress", nil).data()
	if num(prog, "calculated_progress") != 60 || num(prog, "adjustment") != 5 || num(prog, "published_progress") != 65 {
		t.Fatalf("after adjustment: %+v", prog)
	}
	// Adjustment does not alter task values.
	tk := w.pm.must(200, "GET", "/api/v1/tasks/"+delivery, nil).data()
	if num(tk, "completion_pct") != 50 {
		t.Fatal("adjustment must not modify tasks")
	}
	// Bounds & justification enforced.
	if r := w.pm.req("POST", base+"/progress-adjustments", map[string]any{"adjustment": 45, "reason": "Way too much adjustment"}); r.Status != 422 {
		t.Fatalf("out-of-range adjustment: %d", r.Status)
	}
	if r := w.pm.req("POST", base+"/progress-adjustments", map[string]any{"adjustment": 3, "reason": "short"}); r.Status != 422 {
		t.Fatalf("missing justification: %d", r.Status)
	}
	// Employee update recalculates automatically: staff completes installation → 60 + 20 = 80.
	w.staff.must(200, "PATCH", "/api/v1/tasks/"+install, map[string]any{"status": "COMPLETED"})
	prog = w.pm.must(200, "GET", base+"/progress", nil).data()
	if num(prog, "calculated_progress") != 80 || num(prog, "published_progress") != 85 {
		t.Fatalf("after completion: %+v", prog)
	}
	// Cancelling excludes from denominator: cancel delivery (20, 50%) → (20+30+20)/(80) = 87.5
	w.pm.must(200, "PATCH", "/api/v1/tasks/"+delivery, map[string]any{"status": "CANCELLED"})
	prog = w.pm.must(200, "GET", base+"/progress", nil).data()
	if num(prog, "calculated_progress") != 87.5 {
		t.Fatalf("after cancel: %+v", prog)
	}
	// Reverse adjustment → published = calculated; history retained.
	adjs := w.pm.must(200, "GET", base+"/progress-adjustments", nil).list()
	id := str(adjs[0].(map[string]any), "id")
	w.pm.must(200, "POST", "/api/v1/progress-adjustments/"+id+"/reverse", map[string]any{"reason": "Superseded by actual task completion"})
	prog = w.pm.must(200, "GET", base+"/progress", nil).data()
	if num(prog, "published_progress") != 87.5 || num(prog, "adjustment") != 0 {
		t.Fatalf("after reversal: %+v", prog)
	}
	if len(w.pm.must(200, "GET", base+"/progress-adjustments", nil).list()) != 1 {
		t.Fatal("adjustment history must be retained")
	}
	// Phase weights: add a second, empty phase with equal weight → 87.5 × 100/200 = 43.75
	newPhase(w.pm, w.projectID, "Future", 100, map[string]any{"title": "Future work", "start_date": "2026-03-01", "due_date": "2026-03-10"})
	prog = w.pm.must(200, "GET", base+"/progress", nil).data()
	if num(prog, "calculated_progress") != 43.75 {
		t.Fatalf("after adding phase: %+v", prog)
	}
}

func TestDependenciesSchedulingAndBaseline(t *testing.T) {
	e := setup(t)
	w := e.world()
	base := "/api/v1/projects/" + w.projectID
	ph, a := newPhase(w.pm, w.projectID, "Main", 0, map[string]any{"title": "A", "start_date": "2026-02-01", "due_date": "2026-02-05"})
	mk := func(title, s, d string) string {
		return str(w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": ph, "title": title, "start_date": s, "due_date": d}).data(), "id")
	}
	b := mk("B", "2026-02-06", "2026-02-10")
	c := mk("C", "2026-02-11", "2026-02-12")
	w.pm.must(201, "POST", "/api/v1/tasks/"+b+"/dependencies", map[string]any{"predecessor_id": a, "type": "FS"})
	w.pm.must(201, "POST", "/api/v1/tasks/"+c+"/dependencies", map[string]any{"predecessor_id": b, "type": "FS"})
	// Circular dependency rejected.
	if r := w.pm.req("POST", "/api/v1/tasks/"+a+"/dependencies", map[string]any{"predecessor_id": c, "type": "FS"}); r.Status != 422 || r.errCode() != "CIRCULAR_DEPENDENCY" {
		t.Fatalf("cycle: %d %s", r.Status, r.Raw)
	}
	// Baseline approved.
	bl := w.pm.must(201, "POST", base+"/baseline", map[string]any{}).data()
	if num(bl, "version") != 1 {
		t.Fatal("expected baseline v1")
	}
	// Moving A without cascade violates B's FS constraint.
	if r := w.pm.req("PATCH", base+"/schedule", map[string]any{"changes": []map[string]string{{"task_id": a, "start_date": "2026-02-03", "due_date": "2026-02-07"}}}); r.Status != 422 || r.errCode() != "SCHEDULE_CONFLICT" {
		t.Fatalf("expected conflict: %d %s", r.Status, r.Raw)
	}
	// With cascade, B and C shift preserving durations.
	r := w.pm.must(200, "PATCH", base+"/schedule", map[string]any{"cascade": true, "changes": []map[string]string{{"task_id": a, "start_date": "2026-02-03", "due_date": "2026-02-07"}}})
	if n := len(r.data()["applied"].([]any)); n != 3 {
		t.Fatalf("expected 3 applied changes, got %d", n)
	}
	cTask := w.pm.must(200, "GET", "/api/v1/tasks/"+c, nil).data()
	if str(cTask, "start_date") != "2026-02-13" || str(cTask, "due_date") != "2026-02-14" {
		t.Fatalf("C not cascaded: %v %v", cTask["start_date"], cTask["due_date"])
	}
	// Baseline preserved: still shows original dates for C.
	cur := w.pm.must(200, "GET", base+"/baseline", nil).data()
	for _, it := range cur["items"].([]any) {
		m := it.(map[string]any)
		if str(m, "item_id") == c && str(m, "start_date") != "2026-02-11" {
			t.Fatal("baseline must not change when the schedule changes")
		}
	}
	// Re-baselining requires a reason and keeps history.
	if r := w.pm.req("POST", base+"/baseline", map[string]any{}); r.Status != 422 {
		t.Fatalf("rebaseline without reason: %d", r.Status)
	}
	w.pm.must(201, "POST", base+"/baseline", map[string]any{"reason": "Client-approved change order #2"})
	hist := w.pm.must(200, "GET", base+"/baselines", nil).list()
	if len(hist) != 2 {
		t.Fatalf("expected 2 baselines, got %d", len(hist))
	}
	// Gantt schedule payload contains tasks, dependencies and the baseline.
	sched := w.pm.must(200, "GET", base+"/schedule", nil).data()
	if len(sched["tasks"].([]any)) != 3 || len(sched["dependencies"].([]any)) != 2 || sched["baseline"] == nil {
		t.Fatalf("schedule payload incomplete")
	}
	// Subtask must lie inside its parent.
	if r := w.pm.req("POST", base+"/tasks", map[string]any{"phase_id": ph, "parent_task_id": a, "title": "sub", "start_date": "2026-01-01", "due_date": "2026-01-02"}); r.Status != 422 {
		t.Fatalf("subtask outside parent: %d", r.Status)
	}
	w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": ph, "parent_task_id": a, "title": "sub", "start_date": "2026-02-04", "due_date": "2026-02-05"})
}

// TestClientSharingFlow covers the complete client journey and the isolation guarantees.
func TestClientSharingFlow(t *testing.T) {
	e := setup(t)
	w := e.world()
	ctx := context.Background()
	base := "/api/v1/projects/" + w.projectID
	ph, task := newPhase(w.pm, w.projectID, "Main", 0, map[string]any{"title": "Visible task", "assignee_id": w.staffID, "start_date": "2026-01-05", "due_date": "2026-01-20", "weight": 1})
	w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": ph, "title": "Hidden internal task", "client_visible": false, "start_date": "2026-01-05", "due_date": "2026-01-20"})
	w.staff.must(201, "POST", "/api/v1/tasks/"+task+"/comments", map[string]any{"body": "INTERNAL-SECRET-COMMENT about supplier margins"})
	pub := w.pm.upload(base+"/documents", map[string]string{"title": "Method statement", "category": "TECHNICAL_DOCUMENT", "client_visible": "true"}, "method.pdf", pdfBytes)
	if pub.Status != 201 {
		t.Fatalf("upload: %d %s", pub.Status, pub.Raw)
	}
	priv := w.pm.upload(base+"/documents", map[string]string{"title": "PRIVATE-SUBCONTRACT", "category": "CONTRACT"}, "contract.pdf", pdfBytes)
	photo := w.pm.upload(base+"/documents", map[string]string{"title": "Site photo", "client_visible": "true"}, "site.png", pngBytes)
	if photo.Status != 201 || str(photo.data(), "category") != "PHOTOGRAPH" {
		t.Fatalf("photo upload: %d %s", photo.Status, photo.Raw)
	}
	// Disguised executable is rejected.
	if r := w.pm.upload(base+"/documents", nil, "evil.pdf", []byte("MZ\x90\x00 not a pdf")); r.Status != 422 {
		t.Fatalf("content mismatch should be rejected: %d", r.Status)
	}
	ms := str(w.pm.must(201, "POST", base+"/milestones", map[string]any{"title": "Handover", "target_date": "2026-06-01", "requires_approval": true}).data(), "id")

	// Generate link (with notification email).
	created := w.pm.must(201, "POST", base+"/share-links", map[string]any{"label": "Client PMO", "notify_email": "pmo@acme.example", "can_approve_milestones": true}).data()
	token := str(created, "token")
	if len(token) < 43 || !strings.Contains(str(created, "url"), "/share#"+token) {
		t.Fatalf("token/url malformed: %v", created)
	}
	// Only the hash is stored.
	var rawCount, total int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE encode(token_hash,'escape') LIKE '%'||$1||'%'), count(*) FROM client_access_links`, token).Scan(&rawCount, &total)
	if rawCount != 0 || total != 1 {
		t.Fatal("raw share token must never be stored")
	}
	// Listing never returns the token again.
	links := w.pm.must(200, "GET", base+"/share-links", nil)
	if strings.Contains(string(links.Raw), token) {
		t.Fatal("token leaked in list response")
	}

	// Client exchanges the token (no account).
	cl := e.client()
	if r := cl.req("GET", "/api/v1/public/project/overview", nil); r.Status != 401 {
		t.Fatalf("portal without session: %d", r.Status)
	}
	if r := cl.req("POST", "/api/v1/public/access/exchange", map[string]string{"token": token[:len(token)-2] + "xx"}); r.Status != 401 || r.errCode() != "INVALID_LINK" {
		t.Fatalf("tampered token: %d", r.Status)
	}
	cl.must(200, "POST", "/api/v1/public/access/exchange", map[string]string{"token": token})
	ov := cl.must(200, "GET", "/api/v1/public/project/overview", nil)
	if str(ov.data()["project"].(map[string]any), "name") != "Pump Station" {
		t.Fatal("overview should show the project")
	}
	// Collect every portal response and check nothing internal leaks.
	var all strings.Builder
	for _, sec := range []string{"overview", "schedule", "milestones", "updates", "documents", "photos", "reports"} {
		r := cl.must(200, "GET", "/api/v1/public/project/"+sec, nil)
		all.Write(r.Raw)
	}
	blob := all.String()
	for _, forbidden := range []string{"INTERNAL-SECRET-COMMENT", "PRIVATE-SUBCONTRACT", "Hidden internal task", "staff@test.local", "pm@test.local",
		"assignee", "password_hash", "token_hash", "storage_key", "100000", "created_by", "approved_budget", "comments\":\"INTERNAL"} {
		if strings.Contains(blob, forbidden) {
			t.Fatalf("portal leaked %q", forbidden)
		}
	}
	if !strings.Contains(blob, "Method statement") || !strings.Contains(blob, "Visible task") || !strings.Contains(blob, "Site photo") {
		t.Fatal("portal should show published content")
	}
	// Budget disabled by default.
	if r := cl.req("GET", "/api/v1/public/project/budget", nil); r.Status != 403 {
		t.Fatalf("budget should be disabled: %d", r.Status)
	}
	// Authorized download works; private document is not downloadable.
	cl.must(200, "GET", "/api/v1/public/project/documents/"+str(pub.data(), "id")+"/download", nil)
	if r := cl.req("GET", "/api/v1/public/project/documents/"+str(priv.data(), "id")+"/download", nil); r.Status != 404 {
		t.Fatalf("private document downloadable: %d", r.Status)
	}

	// Changes appear automatically: PM publishes a new document → it shows on the next poll.
	w.pm.must(200, "PATCH", "/api/v1/documents/"+str(priv.data(), "id"), map[string]any{"client_visible": true})
	if r := cl.must(200, "GET", "/api/v1/public/project/documents", nil); !strings.Contains(string(r.Raw), "PRIVATE-SUBCONTRACT") {
		t.Fatal("newly published document should appear for the client")
	}
	w.staff.must(200, "PATCH", "/api/v1/tasks/"+task, map[string]any{"completion_pct": 50})
	if p := num(cl.must(200, "GET", "/api/v1/public/project/overview", nil).data()["details"].(map[string]any), "progress"); p != 25 { // hidden internal task (0%) still counts toward overall progress
		t.Fatalf("client progress should reflect update, got %v", p)
	}

	// Milestone completion ≠ approval.
	w.pm.must(200, "PATCH", "/api/v1/milestones/"+ms, map[string]any{"status": "COMPLETED"})
	m := w.pm.must(200, "GET", base+"/milestones", nil).list()[0].(map[string]any)
	if str(m, "status") != "AWAITING_APPROVAL" {
		t.Fatalf("expected AWAITING_APPROVAL, got %s", m["status"])
	}
	if r := cl.req("POST", "/api/v1/public/project/milestones/"+ms+"/decision", map[string]any{"decision": "APPROVED", "name": "K. Lawson"}); r.Status != 403 {
		t.Fatalf("portal POST without portal header must be rejected: %d", r.Status)
	}
	dec := cl.req("POST", "/api/v1/public/project/milestones/"+ms+"/decision", map[string]any{"decision": "APPROVED", "name": "K. Lawson", "comments": "Accepted"}, "X-Portal-Request", "1")
	if dec.Status != 200 || str(dec.data(), "status") != "APPROVED" {
		t.Fatalf("approval: %d %s", dec.Status, dec.Raw)
	}

	// Outbox → notifications & client emails.
	if _, err := e.wk.ProcessOutbox(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wk.SendEmails(ctx, 100); err != nil {
		t.Fatal(err)
	}
	var pending int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE status <> 'DONE'`).Scan(&pending)
	if pending != 0 {
		t.Fatalf("all outbox events should be processed, %d pending", pending)
	}
	joined := strings.Join(e.mail.sent, "\n")
	if !strings.Contains(joined, "pmo@acme.example|[Pump Station] Your approval is requested") {
		t.Fatalf("expected approval request email, got:\n%s", joined)
	}
	notes := w.pm.must(200, "GET", "/api/v1/notifications", nil)
	if !strings.Contains(string(notes.Raw), "Client approved: Handover") {
		t.Fatalf("PM should be notified of the decision: %s", notes.Raw)
	}

	// Cross-project isolation: a second project's documents are unreachable with this session.
	pr2 := str(w.admin.must(201, "POST", "/api/v1/projects", map[string]any{"name": "Other", "client_id": w.clientID, "manager_id": w.pmID,
		"start_date": "2026-01-05", "planned_end_date": "2026-06-30"}).data(), "id")
	other := w.pm.upload("/api/v1/projects/"+pr2+"/documents", map[string]string{"title": "OTHER-PROJECT-DOC", "client_visible": "true"}, "x.pdf", pdfBytes)
	if r := cl.req("GET", "/api/v1/public/project/documents/"+str(other.data(), "id")+"/download", nil); r.Status != 404 {
		t.Fatalf("cross-project document access: %d", r.Status)
	}
	if strings.Contains(string(cl.must(200, "GET", "/api/v1/public/project/documents", nil).Raw), "OTHER-PROJECT-DOC") {
		t.Fatal("other project's documents leaked")
	}

	// Permission change takes effect on existing sessions.
	linkID := str(created["link"].(map[string]any), "id")
	w.pm.must(200, "PATCH", "/api/v1/share-links/"+linkID, map[string]any{"can_view_documents": false})
	if r := cl.req("GET", "/api/v1/public/project/documents", nil); r.Status != 403 {
		t.Fatalf("documents should now be disabled: %d", r.Status)
	}

	// Revocation: open session stops working and the token can no longer be exchanged.
	w.pm.must(204, "DELETE", "/api/v1/share-links/"+linkID, nil)
	if r := cl.req("GET", "/api/v1/public/project/overview", nil); r.Status != 401 {
		t.Fatalf("revoked link session still works: %d", r.Status)
	}
	if r := e.client().req("POST", "/api/v1/public/access/exchange", map[string]string{"token": token}); r.Status != 401 || r.errCode() != "LINK_REVOKED" {
		t.Fatalf("revoked token exchange: %d %s", r.Status, r.Raw)
	}
	logs := w.pm.must(200, "GET", "/api/v1/share-links/"+linkID+"/access-logs", nil)
	if !strings.Contains(string(logs.Raw), "EXCHANGE_SUCCESS") || !strings.Contains(string(logs.Raw), "DOWNLOAD") || !strings.Contains(string(logs.Raw), "EXCHANGE_DENIED") {
		t.Fatalf("access log incomplete: %s", logs.Raw)
	}
}

func TestShareLinkExpiryPasswordAndRegeneration(t *testing.T) {
	e := setup(t)
	w := e.world()
	base := "/api/v1/projects/" + w.projectID
	ctx := context.Background()
	// Expired link.
	created := w.pm.must(201, "POST", base+"/share-links", map[string]any{"expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}).data()
	token, linkID := str(created, "token"), str(created["link"].(map[string]any), "id")
	cl := e.client()
	cl.must(200, "POST", "/api/v1/public/access/exchange", map[string]string{"token": token})
	_, _ = e.pool.Exec(ctx, `UPDATE client_access_links SET expires_at = now() - interval '1 minute' WHERE id=$1`, linkID)
	if r := e.client().req("POST", "/api/v1/public/access/exchange", map[string]string{"token": token}); r.Status != 401 || r.errCode() != "LINK_EXPIRED" {
		t.Fatalf("expired: %d %s", r.Status, r.Raw)
	}
	if r := cl.req("GET", "/api/v1/public/project/overview", nil); r.Status != 401 {
		t.Fatalf("session on expired link must stop: %d", r.Status)
	}
	// Past expiry is rejected at creation.
	if r := w.pm.req("POST", base+"/share-links", map[string]any{"expires_at": "2020-01-01T00:00:00Z"}); r.Status != 422 {
		t.Fatalf("past expiry: %d", r.Status)
	}
	// Password-protected link.
	pw := w.pm.must(201, "POST", base+"/share-links", map[string]any{"password": "client-secret-1"}).data()
	if r := e.client().req("POST", "/api/v1/public/access/exchange", map[string]string{"token": str(pw, "token")}); r.errCode() != "PASSWORD_REQUIRED" {
		t.Fatalf("password required: %s", r.Raw)
	}
	if r := e.client().req("POST", "/api/v1/public/access/exchange", map[string]string{"token": str(pw, "token"), "password": "nope"}); r.errCode() != "INVALID_PASSWORD" {
		t.Fatalf("bad password: %s", r.Raw)
	}
	e.client().must(200, "POST", "/api/v1/public/access/exchange", map[string]string{"token": str(pw, "token"), "password": "client-secret-1"})
	// Regeneration invalidates the old token.
	pwID := str(pw["link"].(map[string]any), "id")
	regen := w.pm.must(200, "POST", "/api/v1/share-links/"+pwID+"/regenerate", nil).data()
	if r := e.client().req("POST", "/api/v1/public/access/exchange", map[string]string{"token": str(pw, "token"), "password": "client-secret-1"}); r.Status != 401 {
		t.Fatalf("old token after regenerate: %d", r.Status)
	}
	e.client().must(200, "POST", "/api/v1/public/access/exchange", map[string]string{"token": str(regen, "token"), "password": "client-secret-1"})
}

func TestDocumentPermissionsAndAudit(t *testing.T) {
	e := setup(t)
	w := e.world()
	ctx := context.Background()
	base := "/api/v1/projects/" + w.projectID
	ph, mine := newPhase(w.pm, w.projectID, "Main", 0, map[string]any{"title": "Mine", "assignee_id": w.staffID, "start_date": "2026-01-05", "due_date": "2026-01-20"})
	theirs := str(w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": ph, "title": "Theirs", "assignee_id": w.staff2ID, "start_date": "2026-01-05", "due_date": "2026-01-20"}).data(), "id")
	// Staff can upload evidence to their own task (forced internal), not to others' or to the project.
	ev := w.staff.upload(base+"/documents", map[string]string{"task_id": mine, "client_visible": "true"}, "evidence.jpg", append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), make([]byte, 64)...))
	if ev.Status != 201 || ev.data()["client_visible"] != false {
		t.Fatalf("staff evidence: %d %s", ev.Status, ev.Raw)
	}
	if r := w.staff.upload(base+"/documents", map[string]string{"task_id": theirs}, "e.pdf", pdfBytes); r.Status != 403 {
		t.Fatalf("staff upload to other's task: %d", r.Status)
	}
	if r := w.staff.upload(base+"/documents", nil, "e.pdf", pdfBytes); r.Status != 403 {
		t.Fatalf("staff project-level upload: %d", r.Status)
	}
	// Invoices are hidden from staff.
	inv := w.pm.upload(base+"/documents", map[string]string{"category": "INVOICE", "title": "INV-001"}, "inv.pdf", pdfBytes)
	if r := w.staff.must(200, "GET", base+"/documents", nil); strings.Contains(string(r.Raw), "INV-001") {
		t.Fatal("staff must not see invoices")
	}
	if r := w.staff.req("GET", "/api/v1/documents/"+str(inv.data(), "id")+"/download", nil); r.Status != 404 {
		t.Fatalf("staff invoice download: %d", r.Status)
	}
	if r := w.pm.must(200, "GET", "/api/v1/documents/"+str(inv.data(), "id")+"/download", nil); !strings.HasPrefix(str(r.data(), "url"), "memory://projects/") {
		t.Fatal("expected signed URL")
	}
	// Object stored under a random key, not the user filename.
	var key string
	_ = e.pool.QueryRow(ctx, `SELECT storage_key FROM documents WHERE id=$1`, str(inv.data(), "id")).Scan(&key)
	if strings.Contains(key, "inv.pdf") || !e.store.Has(key) {
		t.Fatalf("unexpected storage key %q", key)
	}
	// Soft delete keeps history.
	w.pm.must(204, "DELETE", "/api/v1/documents/"+str(inv.data(), "id"), nil)
	var deleted int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM documents WHERE id=$1 AND deleted_at IS NOT NULL`, str(inv.data(), "id")).Scan(&deleted)
	if deleted != 1 {
		t.Fatal("document should be soft-deleted")
	}
	// Audit trail recorded and immutable.
	acts := w.admin.must(200, "GET", "/api/v1/audit-logs?page_size=200", nil)
	for _, a := range []string{"project.created", "task.created", "document.uploaded", "document.deleted", "user.created", "client.created"} {
		if !strings.Contains(string(acts.Raw), `"`+a+`"`) {
			t.Fatalf("audit missing %s", a)
		}
	}
	if _, err := e.pool.Exec(ctx, `UPDATE activity_logs SET action='tampered'`); err == nil {
		t.Fatal("audit log must be append-only")
	}
	if _, err := e.pool.Exec(ctx, `DELETE FROM activity_logs`); err == nil {
		t.Fatal("audit log must not be deletable")
	}
}

func TestReportsDashboardAndArchive(t *testing.T) {
	e := setup(t)
	w := e.world()
	base := "/api/v1/projects/" + w.projectID
	_, tid := newPhase(w.pm, w.projectID, "Main", 0, map[string]any{"title": "Work", "start_date": "2026-01-05", "due_date": "2026-01-10"})
	w.pm.must(200, "PATCH", "/api/v1/tasks/"+tid, map[string]any{"status": "COMPLETED", "actual_completion_date": time.Now().Format("2006-01-02")})
	w.pm.upload(base+"/documents", map[string]string{"title": "Progress photo", "client_visible": "true"}, "p.png", pngBytes)
	w.pm.must(201, "POST", base+"/expenses", map[string]any{"category": "MATERIALS", "description": "Pipes", "amount": 2500.5, "transaction_date": "2026-01-10"})
	budget := w.pm.must(200, "GET", base+"/budget", nil).data()["summary"].(map[string]any)
	if num(budget, "spent") != 2500.5 || num(budget, "remaining") != 97499.5 {
		t.Fatalf("budget: %+v", budget)
	}
	today := time.Now().Format("2006-01-02")
	rep := w.pm.must(201, "POST", base+"/reports", map[string]any{"title": "January report", "period_start": "2026-01-01", "period_end": today, "client_visible": true}).data()
	var key string
	_ = e.pool.QueryRow(context.Background(), `SELECT storage_key FROM project_reports WHERE id=$1`, rep["id"]).Scan(&key)
	rc, err := e.store.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 5)
	_, _ = io.ReadFull(rc, head)
	if string(head) != "%PDF-" {
		t.Fatalf("report is not a PDF: %q", head)
	}
	dash := w.admin.must(200, "GET", "/api/v1/dashboard", nil).data()
	kpis := dash["kpis"].(map[string]any)
	if num(kpis, "total") != 1 || num(kpis, "active") != 1 {
		t.Fatalf("dashboard kpis: %+v", kpis)
	}
	if dash["show_financials"] != true {
		t.Fatal("admin should see financials")
	}
	// Filter by a different manager → empty
	if n := num(w.admin.must(200, "GET", "/api/v1/dashboard?manager_id="+w.staffID, nil).data()["kpis"].(map[string]any), "total"); n != 0 {
		t.Fatalf("filtered dashboard: %v", n)
	}
	// Archive blocks writes; unarchive restores status.
	w.pm.must(200, "POST", base+"/archive", nil)
	if r := w.pm.req("POST", base+"/phases", map[string]any{"name": "X"}); r.Status != 409 {
		t.Fatalf("write to archived project: %d", r.Status)
	}
	p := w.pm.must(200, "POST", base+"/unarchive", nil).data()
	if str(p, "status") != "ACTIVE" {
		t.Fatalf("unarchive should restore status, got %s", p["status"])
	}
	_ = models.RoleStaff
}

func testLogWriter() io.Writer {
	if os.Getenv("TEST_LOG") != "" {
		return os.Stderr
	}
	return io.Discard
}

func TestClientContacts(t *testing.T) {
	e := setup(t)
	w := e.world()
	contacts := func(r resp) []any { c, _ := r.data()["contacts"].([]any); return c }

	// A client must have at least one contact person: missing or empty lists are rejected.
	if r := w.admin.req("POST", "/api/v1/clients", map[string]any{"name": "No Contacts Ltd"}); r.Status != 422 || r.errCode() != "VALIDATION_FAILED" {
		t.Fatalf("create without contacts: %d %s", r.Status, r.Raw)
	}
	if r := w.admin.req("POST", "/api/v1/clients", map[string]any{"name": "No Contacts Ltd", "contacts": []map[string]any{}}); r.Status != 422 {
		t.Fatalf("create with empty contacts: %d", r.Status)
	}
	var created int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM clients WHERE name='No Contacts Ltd'`).Scan(&created)
	if created != 0 {
		t.Fatal("a rejected client must not be saved")
	}

	// Several contacts: the first one becomes the primary contact.
	multi := w.pm.must(201, "POST", "/api/v1/clients", map[string]any{"name": "Multi Contact Co", "contacts": []map[string]any{
		{"name": "Alice Primary", "role": "Director", "email": "alice@multi.example", "phone": "+1 555 0100"},
		{"name": "Bob Billing", "email": "bob@multi.example"},
		{"name": "Cara Site"},
	}})
	id := str(multi.data(), "id")
	got := contacts(multi)
	if len(got) != 3 || str(multi.data(), "contact_name") != "Alice Primary" || str(multi.data(), "contact_email") != "alice@multi.example" {
		t.Fatalf("unexpected contacts: %s", multi.Raw)
	}
	if got[0].(map[string]any)["is_primary"] != true || got[1].(map[string]any)["is_primary"] != false {
		t.Fatal("only the first contact should be primary")
	}
	// Detail read returns them in order; the list view exposes the primary contact and a count.
	detail := w.pm.must(200, "GET", "/api/v1/clients/"+id, nil)
	if len(contacts(detail)) != 3 || str(contacts(detail)[2].(map[string]any), "name") != "Cara Site" {
		t.Fatalf("detail contacts: %s", detail.Raw)
	}
	list := w.pm.must(200, "GET", "/api/v1/clients?search=bob@multi", nil).list()
	if len(list) != 1 || num(list[0].(map[string]any), "contact_count") != 3 {
		t.Fatalf("search by any contact's email should find the client: %v", list)
	}

	// Updating without `contacts` leaves them alone; with `contacts` replaces the whole list.
	w.pm.must(200, "PATCH", "/api/v1/clients/"+id, map[string]any{"notes": "VIP"})
	if len(contacts(w.pm.must(200, "GET", "/api/v1/clients/"+id, nil))) != 3 {
		t.Fatal("contacts must be unchanged when omitted")
	}
	upd := w.pm.must(200, "PATCH", "/api/v1/clients/"+id, map[string]any{"contacts": []map[string]any{{"name": "Bob Billing", "email": "bob@multi.example"}}})
	if len(contacts(upd)) != 1 || str(upd.data(), "contact_name") != "Bob Billing" {
		t.Fatalf("replace: %s", upd.Raw)
	}
	// The last contact cannot be removed, and the existing one stays untouched by the rejected request.
	if r := w.pm.req("PATCH", "/api/v1/clients/"+id, map[string]any{"contacts": []map[string]any{}}); r.Status != 422 {
		t.Fatalf("clearing all contacts must be rejected: %d", r.Status)
	}
	if got := contacts(w.pm.must(200, "GET", "/api/v1/clients/"+id, nil)); len(got) != 1 {
		t.Fatalf("contact should remain after rejected clear: %v", got)
	}
	// Older clients that have no contact must get one when edited.
	_, _ = e.pool.Exec(context.Background(), `DELETE FROM client_contacts WHERE client_id=$1`, id)
	if r := w.pm.req("PATCH", "/api/v1/clients/"+id, map[string]any{"notes": "edited"}); r.Status != 422 {
		t.Fatalf("editing a client with no contact must require one: %d", r.Status)
	}
	w.pm.must(200, "PATCH", "/api/v1/clients/"+id, map[string]any{"notes": "edited", "contacts": []map[string]any{{"name": "New Contact"}}})

	// Validation: a name is required for each contact and emails must be valid.
	if r := w.pm.req("POST", "/api/v1/clients", map[string]any{"name": "Bad", "contacts": []map[string]any{{"name": "", "email": "x@y.example"}}}); r.Status != 422 {
		t.Fatalf("nameless contact: %d", r.Status)
	}
	if r := w.pm.req("POST", "/api/v1/clients", map[string]any{"name": "Bad2", "contacts": []map[string]any{{"name": "Ok"}, {"name": "Worse", "email": "not-an-email"}}}); r.Status != 422 {
		t.Fatalf("bad email: %d", r.Status)
	}
	// Staff cannot see client contact details.
	if r := w.staff.req("GET", "/api/v1/clients/"+id, nil); r.Status != 403 {
		t.Fatalf("staff client access: %d", r.Status)
	}
}

// Email is optional: with no SMTP server configured nothing is queued, but in-app notifications still work and the
// UI is told that email is off.
func TestEmailIsOptional(t *testing.T) {
	e := setup(t, func(c *config.Config) { c.SMTPHost = "" })
	w := e.world()
	ctx := context.Background()
	base := "/api/v1/projects/" + w.projectID

	if r := e.client().must(200, "GET", "/api/v1/settings/public", nil); r.data()["email_enabled"] != false {
		t.Fatalf("public settings should report email as disabled: %s", r.Raw)
	}

	// Staff opt in to email, a client link asks for notification emails, and events happen.
	w.staff.must(200, "PUT", "/api/v1/notifications/preferences", []map[string]any{{"type": "TASK_ASSIGNED", "in_app": true, "email": true}})
	newPhase(w.pm, w.projectID, "Main", 0, map[string]any{"title": "Dig", "assignee_id": w.staffID, "start_date": "2026-01-05", "due_date": "2026-01-20"})
	w.pm.must(201, "POST", base+"/share-links", map[string]any{"notify_email": "client@acme.example"})
	w.pm.must(201, "POST", base+"/updates", map[string]any{"title": "Weekly", "period_start": "2026-01-01", "period_end": "2026-01-07", "client_visible": true, "publish": true})

	if _, err := e.wk.ProcessOutbox(ctx, 200); err != nil {
		t.Fatal(err)
	}
	var queued, pending int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM email_deliveries`).Scan(&queued)
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE status <> 'DONE'`).Scan(&pending)
	if queued != 0 {
		t.Fatalf("no emails may be queued without an SMTP server, got %d", queued)
	}
	if pending != 0 {
		t.Fatalf("events must still be processed, %d pending", pending)
	}
	// In-app notification for the assignee is unaffected.
	if r := w.staff.must(200, "GET", "/api/v1/notifications", nil); !strings.Contains(string(r.Raw), "New task assigned: Dig") {
		t.Fatalf("in-app notification missing: %s", r.Raw)
	}
}

func TestEmailEnabledReportedWhenConfigured(t *testing.T) {
	e := setup(t)
	if r := e.client().must(200, "GET", "/api/v1/settings/public", nil); r.data()["email_enabled"] != true {
		t.Fatalf("public settings should report email as enabled: %s", r.Raw)
	}
}

func TestBootstrapAdmin(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `DELETE FROM users`); err != nil { // simulate a brand-new deployment with no users
		t.Fatal(err)
	}
	count := func() (n int) { _ = e.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); return }

	// A weak password is refused with a message naming the variable to fix, and creates nothing.
	for _, weak := range []string{"", "short1A", "alllowercase123", "NOLOWERCASE123"} {
		created, err := seed.BootstrapAdmin(ctx, e.svc, "owner@company.test", "Owner", weak)
		if err == nil || created || !strings.Contains(err.Error(), "BOOTSTRAP_ADMIN_PASSWORD") {
			t.Fatalf("weak password %q: created=%v err=%v", weak, created, err)
		}
	}
	if count() != 0 {
		t.Fatal("no user may be created with a weak password")
	}

	created, err := seed.BootstrapAdmin(ctx, e.svc, "owner@company.test", "Owner", "Str0ngBootstrapPass")
	if err != nil || !created || count() != 1 {
		t.Fatalf("strong password: created=%v err=%v users=%d", created, err, count())
	}
	e.login("owner@company.test", "Str0ngBootstrapPass") // the administrator can sign in

	// Safe to leave configured: it never creates a second admin or touches existing accounts.
	if created, err := seed.BootstrapAdmin(ctx, e.svc, "other@company.test", "Other", "An0therStrongPass"); err != nil || created || count() != 1 {
		t.Fatalf("second run must do nothing: created=%v err=%v users=%d", created, err, count())
	}
}

func TestDefaultCompanyNameIsJaybusAndCustomNamesSurviveMigration(t *testing.T) {
	e := setup(t)
	dsn := os.Getenv("TEST_DATABASE_URL")
	name := func() string {
		return str(e.client().must(200, "GET", "/api/v1/settings/public", nil).data(), "company_name")
	}
	if name() != "Jaybus" {
		t.Fatalf("a new installation should be called Jaybus, got %q", name())
	}

	// A name chosen in Settings is never overwritten when the rename migration is re-applied.
	admin := e.login("admin@test.local", "AdminPass123")
	admin.must(200, "PATCH", "/api/v1/settings", map[string]any{"company_name": "Acme Corp"})
	if _, err := database.Migrate(dsn, "down"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Migrate(dsn, "up"); err != nil {
		t.Fatal(err)
	}
	if name() != "Acme Corp" {
		t.Fatalf("a custom company name must survive the migration, got %q", name())
	}

	// The original placeholder (an existing deployment that never renamed itself) becomes Jaybus.
	if _, err := database.Migrate(dsn, "down"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE system_settings SET value = '"Your Company Ltd"'::jsonb WHERE key = 'company_name'`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Migrate(dsn, "up"); err != nil {
		t.Fatal(err)
	}
	if name() != "Jaybus" {
		t.Fatalf("the placeholder name should become Jaybus, got %q", name())
	}
}

// Every phase must have at least one task: it is created together with its first task, and the last task cannot be
// moved out of it.
func TestEveryPhaseHasAtLeastOneTask(t *testing.T) {
	e := setup(t)
	w := e.world()
	base := "/api/v1/projects/" + w.projectID
	phaseCount := func() int { return len(w.pm.must(200, "GET", base+"/phases", nil).list()) }
	taskCount := func() int { return len(w.pm.must(200, "GET", base+"/tasks", nil).list()) }

	// A phase without a first task is refused, and nothing is created.
	r := w.pm.req("POST", base+"/phases", map[string]any{"name": "Empty"})
	if r.Status != 422 || r.errCode() != "VALIDATION_FAILED" || !strings.Contains(string(r.Raw), "first_task") {
		t.Fatalf("phase without a task: %d %s", r.Status, r.Raw)
	}
	// An invalid first task rolls the whole thing back (no half-created phase) and names the faulty field.
	r = w.pm.req("POST", base+"/phases", map[string]any{"name": "Broken", "first_task": map[string]any{"title": "No dates"}})
	if r.Status != 422 || !strings.Contains(string(r.Raw), "first_task.start_date") {
		t.Fatalf("invalid first task: %d %s", r.Status, r.Raw)
	}
	if phaseCount() != 0 || taskCount() != 0 {
		t.Fatalf("a rejected phase must leave nothing behind: %d phases, %d tasks", phaseCount(), taskCount())
	}
	// People without access still just get "not found", never validation details.
	if r := w.pm2.req("POST", base+"/phases", map[string]any{"name": "Nope"}); r.Status != 404 {
		t.Fatalf("no access: %d", r.Status)
	}

	// Creating a phase creates its first task atomically and returns both; progress counts it.
	a, a1 := newPhase(w.pm, w.projectID, "Design", 1, map[string]any{"title": "Survey", "start_date": "2026-01-05", "due_date": "2026-01-10", "weight": 2})
	b, _ := newPhase(w.pm, w.projectID, "Build", 1, map[string]any{"title": "Dig", "start_date": "2026-01-11", "due_date": "2026-01-20"})
	if phaseCount() != 2 || taskCount() != 2 {
		t.Fatalf("expected 2 phases and 2 tasks, got %d and %d", phaseCount(), taskCount())
	}
	got := w.pm.must(200, "GET", "/api/v1/tasks/"+a1, nil).data()
	if str(got, "phase_id") != a || str(got, "title") != "Survey" {
		t.Fatalf("first task should belong to the new phase: %v", got)
	}

	// The only task of a phase cannot be moved out of it ...
	r = w.pm.req("PATCH", "/api/v1/tasks/"+a1, map[string]any{"phase_id": b})
	if r.Status != 422 || !strings.Contains(string(r.Raw), "without any task") {
		t.Fatalf("moving the last task out of a phase: %d %s", r.Status, r.Raw)
	}
	if str(w.pm.must(200, "GET", "/api/v1/tasks/"+a1, nil).data(), "phase_id") != a {
		t.Fatal("a refused move must not change the task")
	}
	// ... but once the phase has another task, it can be (and its subtasks follow it).
	a2 := str(w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": a, "title": "Report", "start_date": "2026-01-05", "due_date": "2026-01-10"}).data(), "id")
	sub := str(w.pm.must(201, "POST", base+"/tasks", map[string]any{"phase_id": a, "parent_task_id": a1, "title": "Sub", "start_date": "2026-01-06", "due_date": "2026-01-07"}).data(), "id")
	w.pm.must(200, "PATCH", "/api/v1/tasks/"+a1, map[string]any{"phase_id": b})
	if str(w.pm.must(200, "GET", "/api/v1/tasks/"+a1, nil).data(), "phase_id") != b || str(w.pm.must(200, "GET", "/api/v1/tasks/"+sub, nil).data(), "phase_id") != b {
		t.Fatal("the task and its subtask should now be in the other phase")
	}
	// Now "Design" holds only "Report" again, which therefore cannot leave either.
	if r := w.pm.req("PATCH", "/api/v1/tasks/"+a2, map[string]any{"phase_id": b}); r.Status != 422 {
		t.Fatalf("last remaining task: %d", r.Status)
	}
}
