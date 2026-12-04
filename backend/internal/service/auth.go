package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/security"
)

type AuthService struct{ *Deps }

var errBadCredentials = httpx.NewError(http.StatusUnauthorized, "INVALID_CREDENTIALS", "Email or password is incorrect")

type LoginResult struct {
	User         *models.User
	SessionToken string
}

// Login verifies credentials and creates a server-side session.
func (s *AuthService) Login(ctx context.Context, email, password, ip, ua string) (*LoginResult, error) {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return nil, errBadCredentials
	}
	u, err := repository.UserByEmail(ctx, s.DB, email)
	if errors.Is(err, pgx.ErrNoRows) {
		security.VerifyDummy(password)
		s.Log.WarnContext(ctx, "login failed: unknown email", "ip", ip)
		return nil, errBadCredentials
	}
	if err != nil {
		return nil, err
	}
	ok, err := security.VerifyPassword(password, u.PasswordHash)
	if err != nil || !ok {
		s.Log.WarnContext(ctx, "login failed: bad password", "user_id", u.ID, "ip", ip)
		return nil, errBadCredentials
	}
	if !u.IsActive {
		return nil, httpx.NewError(http.StatusForbidden, "ACCOUNT_DISABLED", "This account has been deactivated")
	}
	token, err := security.NewToken()
	if err != nil {
		return nil, err
	}
	now := s.now()
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := repository.InsertEmployeeSession(ctx, tx, u.ID, s.Hasher.Hash(token), now.Add(s.Cfg.EmployeeIdleTTL), now.Add(s.Cfg.EmployeeMaxTTL), ip, truncate(ua, 300)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET last_login_at = now() WHERE id = $1`, u.ID); err != nil {
			return err
		}
		actor := models.Actor{ID: u.ID, Name: u.FullName, Role: u.Role}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "auth.login", EntityType: "user", EntityID: &u.ID, Metadata: map[string]string{"ip": ip}})
	})
	if err != nil {
		return nil, err
	}
	return &LoginResult{User: u, SessionToken: token}, nil
}

// Authenticate resolves a session token to an actor, sliding the idle expiry.
func (s *AuthService) Authenticate(ctx context.Context, token string) (*models.User, error) {
	if token == "" {
		return nil, httpx.ErrUnauthorized
	}
	su, err := repository.SessionByHash(ctx, s.DB, s.Hasher.Hash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.ErrUnauthorized
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	if now.After(su.ExpiresAt) || now.After(su.AbsoluteExpiresAt) || !su.IsActive {
		return nil, httpx.ErrUnauthorized
	}
	if now.Sub(su.LastSeenAt).Seconds() > 60 {
		exp := now.Add(s.Cfg.EmployeeIdleTTL)
		if exp.After(su.AbsoluteExpiresAt) {
			exp = su.AbsoluteExpiresAt
		}
		if err := repository.TouchSession(ctx, s.DB, su.SessionID, exp); err != nil {
			s.Log.WarnContext(ctx, "touch session failed", "err", err)
		}
	}
	u := su.User
	return &u, nil
}

func (s *AuthService) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return repository.RevokeSessionByHash(ctx, s.DB, s.Hasher.Hash(token))
}

// ChangePassword verifies the current password, stores the new hash and revokes other sessions.
func (s *AuthService) ChangePassword(ctx context.Context, actor models.Actor, current, next, currentToken string) error {
	u, err := repository.UserByID(ctx, s.DB, actor.ID)
	if err != nil {
		return err
	}
	ok, _ := security.VerifyPassword(current, u.PasswordHash)
	if !ok {
		return httpx.Unprocessable("VALIDATION_FAILED", "Current password is incorrect", map[string]any{"current_password": "is incorrect"})
	}
	if msg := security.ValidatePasswordStrength(next); msg != "" {
		return httpx.Unprocessable("VALIDATION_FAILED", "New password is too weak", map[string]any{"new_password": msg})
	}
	hash, err := security.HashPassword(next)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		u.PasswordHash = hash
		if err := repository.UpdateUser(ctx, tx, u); err != nil {
			return err
		}
		if err := repository.RevokeUserSessions(ctx, tx, u.ID, s.Hasher.Hash(currentToken)); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "user.password_changed", EntityType: "user", EntityID: &u.ID})
	})
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
