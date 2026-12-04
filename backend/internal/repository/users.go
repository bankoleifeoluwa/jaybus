package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/models"
)

const userCols = `id, email, full_name, password_hash, role, job_title, phone, is_active, last_login_at, created_at, updated_at`

func UserByID(ctx context.Context, q database.DBTX, id uuid.UUID) (*models.User, error) {
	return onePtr[models.User](ctx, q, `SELECT `+userCols+` FROM users WHERE id = $1`, id)
}

func UserByEmail(ctx context.Context, q database.DBTX, email string) (*models.User, error) {
	return onePtr[models.User](ctx, q, `SELECT `+userCols+` FROM users WHERE lower(email) = lower($1)`, email)
}

type UserFilter struct {
	Role   string
	Active *bool
	Search string
	Limit  int
	Offset int
}

func ListUsers(ctx context.Context, q database.DBTX, f UserFilter) ([]models.User, int, error) {
	w := &where{}
	if f.Role != "" {
		w.add("role = ?", f.Role)
	}
	if f.Active != nil {
		w.add("is_active = ?", *f.Active)
	}
	if f.Search != "" {
		w.add("(full_name ILIKE ? OR email ILIKE ?)", "%"+f.Search+"%", "%"+f.Search+"%")
	}
	total, err := count(ctx, q, `SELECT count(*) FROM users WHERE `+w.sql(), w.args...)
	if err != nil {
		return nil, 0, err
	}
	lim, off := w.arg(f.Limit), w.arg(f.Offset)
	users, err := list[models.User](ctx, q, `SELECT `+userCols+` FROM users WHERE `+w.sql()+` ORDER BY full_name LIMIT `+lim+` OFFSET `+off, w.args...)
	return users, total, err
}

func InsertUser(ctx context.Context, q database.DBTX, u *models.User) error {
	return q.QueryRow(ctx, `INSERT INTO users (email, full_name, password_hash, role, job_title, phone, is_active)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id, created_at, updated_at`,
		u.Email, u.FullName, u.PasswordHash, u.Role, u.JobTitle, u.Phone, u.IsActive).Scan(&u.ID, &u.CreatedAt, &u.UpdatedAt)
}

func UpdateUser(ctx context.Context, q database.DBTX, u *models.User) error {
	return q.QueryRow(ctx, `UPDATE users SET full_name=$2, role=$3, job_title=$4, phone=$5, is_active=$6, password_hash=$7, email=$8, updated_at=now()
		WHERE id=$1 RETURNING updated_at`, u.ID, u.FullName, u.Role, u.JobTitle, u.Phone, u.IsActive, u.PasswordHash, u.Email).Scan(&u.UpdatedAt)
}

func CountActiveAdmins(ctx context.Context, q database.DBTX) (int, error) {
	return count(ctx, q, `SELECT count(*) FROM users WHERE role='SUPER_ADMIN' AND is_active`)
}

// ---- Employee sessions ----

func InsertEmployeeSession(ctx context.Context, q database.DBTX, userID uuid.UUID, hash []byte, idle, absolute time.Time, ip, ua string) error {
	_, err := q.Exec(ctx, `INSERT INTO employee_sessions (user_id, token_hash, expires_at, absolute_expires_at, ip, user_agent) VALUES ($1,$2,$3,$4,$5,$6)`,
		userID, hash, idle, absolute, ip, ua)
	return err
}

type SessionUser struct {
	SessionID         uuid.UUID `db:"session_id"`
	ExpiresAt         time.Time `db:"expires_at"`
	AbsoluteExpiresAt time.Time `db:"absolute_expires_at"`
	LastSeenAt        time.Time `db:"last_seen_at"`
	models.User
}

func SessionByHash(ctx context.Context, q database.DBTX, hash []byte) (*SessionUser, error) {
	return onePtr[SessionUser](ctx, q, `SELECT s.id AS session_id, s.expires_at, s.absolute_expires_at, s.last_seen_at,
		u.id, u.email, u.full_name, u.password_hash, u.role, u.job_title, u.phone, u.is_active, u.last_login_at, u.created_at, u.updated_at
		FROM employee_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL`, hash)
}

func TouchSession(ctx context.Context, q database.DBTX, id uuid.UUID, expires time.Time) error {
	_, err := q.Exec(ctx, `UPDATE employee_sessions SET last_seen_at = now(), expires_at = $2 WHERE id = $1`, id, expires)
	return err
}

func RevokeSessionByHash(ctx context.Context, q database.DBTX, hash []byte) error {
	_, err := q.Exec(ctx, `UPDATE employee_sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, hash)
	return err
}

func RevokeUserSessions(ctx context.Context, q database.DBTX, userID uuid.UUID, exceptHash []byte) error {
	_, err := q.Exec(ctx, `UPDATE employee_sessions SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL AND ($2::bytea IS NULL OR token_hash <> $2)`, userID, exceptHash)
	return err
}
