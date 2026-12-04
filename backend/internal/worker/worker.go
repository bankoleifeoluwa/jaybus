// Package worker runs background jobs: outbox dispatch, email delivery and periodic maintenance.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/company/projectsystem/internal/database"
	"github.com/company/projectsystem/internal/mailer"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/service"
)

type Worker struct {
	DB       *pgxpool.Pool
	Svc      *service.Services
	Mailer   mailer.Mailer
	Log      *slog.Logger
	Interval time.Duration
}

const (
	maxOutboxAttempts = 10
	maxEmailAttempts  = 8
)

func backoff(attempt int) time.Duration {
	d := time.Duration(math.Pow(2, float64(attempt))) * 30 * time.Second
	if d > 6*time.Hour {
		d = 6 * time.Hour
	}
	return d
}

// Run blocks until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) {
	if w.Interval == 0 {
		w.Interval = 3 * time.Second
	}
	w.Log.Info("background worker started")
	tick := time.NewTicker(w.Interval)
	maint := time.NewTicker(15 * time.Minute)
	defer tick.Stop()
	defer maint.Stop()
	w.Maintenance(ctx)
	for {
		select {
		case <-ctx.Done():
			w.Log.Info("background worker stopped")
			return
		case <-tick.C:
			if _, err := w.ProcessOutbox(ctx, 50); err != nil && !errors.Is(err, context.Canceled) {
				w.Log.Error("outbox processing failed", "err", err)
			}
			if _, err := w.SendEmails(ctx, 20); err != nil && !errors.Is(err, context.Canceled) {
				w.Log.Error("email sending failed", "err", err)
			}
		case <-maint.C:
			w.Maintenance(ctx)
		}
	}
}

// ProcessOutbox dispatches pending events. Each event is processed in its own transaction together with its
// side effects (notifications, queued emails) so an event is never lost nor applied twice.
func (w *Worker) ProcessOutbox(ctx context.Context, limit int) (int, error) {
	processed := 0
	for i := 0; i < limit; i++ {
		done, err := w.processOne(ctx)
		if err != nil {
			return processed, err
		}
		if !done {
			break
		}
		processed++
	}
	return processed, nil
}

func (w *Worker) processOne(ctx context.Context) (bool, error) {
	tx, err := w.DB.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var e models.OutboxEvent
	err = tx.QueryRow(ctx, `SELECT id, event_type, aggregate_type, aggregate_id, project_id, payload, attempts, created_at FROM outbox_events
		WHERE status='PENDING' AND available_at <= now() ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED`).
		Scan(&e.ID, &e.EventType, &e.AggregateType, &e.AggregateID, &e.ProjectID, &e.Payload, &e.Attempts, &e.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// Dispatch inside a savepoint so a handler failure can be recorded without losing the lock.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return false, err
	}
	derr := w.Svc.Notifications.Dispatch(ctx, sp, e)
	if derr == nil {
		if err := sp.Commit(ctx); err != nil {
			return false, err
		}
		if _, err := tx.Exec(ctx, `UPDATE outbox_events SET status='DONE', attempts=attempts+1, processed_at=now(), last_error=NULL WHERE id=$1`, e.ID); err != nil {
			return false, err
		}
	} else {
		_ = sp.Rollback(ctx)
		status := "PENDING"
		if e.Attempts+1 >= maxOutboxAttempts {
			status = "FAILED"
		}
		w.Log.Warn("outbox event failed", "id", e.ID, "type", e.EventType, "attempt", e.Attempts+1, "err", derr)
		if _, err := tx.Exec(ctx, `UPDATE outbox_events SET status=$2, attempts=attempts+1, last_error=$3, available_at=now()+$4::interval WHERE id=$1`,
			e.ID, status, derr.Error(), fmt.Sprintf("%d seconds", int(backoff(e.Attempts).Seconds()))); err != nil {
			return false, err
		}
	}
	return true, tx.Commit(ctx)
}

// SendEmails delivers queued emails with exponential back-off on failure.
func (w *Worker) SendEmails(ctx context.Context, limit int) (int, error) {
	sent := 0
	for i := 0; i < limit; i++ {
		var id, to, subject, body string
		var attempts int
		err := database.WithTx(ctx, w.DB, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `SELECT id::text, to_address, subject, body_text, attempts FROM email_deliveries WHERE status='PENDING' AND next_attempt_at <= now()
				ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &to, &subject, &body, &attempts)
			if err != nil {
				return err
			}
			// Claim the row by pushing next_attempt_at forward so concurrent workers skip it while we send.
			_, err = tx.Exec(ctx, `UPDATE email_deliveries SET next_attempt_at = now() + interval '5 minutes' WHERE id=$1`, id)
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return sent, nil
		}
		if err != nil {
			return sent, err
		}
		sendErr := w.Mailer.Send(ctx, to, subject, body)
		if sendErr == nil {
			_, err = w.DB.Exec(ctx, `UPDATE email_deliveries SET status='SENT', sent_at=now(), attempts=attempts+1, last_error=NULL WHERE id=$1`, id)
			sent++
		} else {
			status := "PENDING"
			if attempts+1 >= maxEmailAttempts {
				status = "FAILED"
			}
			w.Log.Warn("email delivery failed", "id", id, "attempt", attempts+1, "err", sendErr)
			_, err = w.DB.Exec(ctx, `UPDATE email_deliveries SET status=$2, attempts=attempts+1, last_error=$3, next_attempt_at=now()+$4::interval WHERE id=$1`,
				id, status, sendErr.Error(), fmt.Sprintf("%d seconds", int(backoff(attempts).Seconds())))
		}
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}

// Maintenance marks overdue milestones, flags delayed projects and purges expired sessions.
func (w *Worker) Maintenance(ctx context.Context) {
	if err := w.Svc.Milestones.MarkOverdue(ctx); err != nil {
		w.Log.Error("mark overdue milestones failed", "err", err)
	}
	if err := w.Svc.Projects.FlagDelayed(ctx); err != nil {
		w.Log.Error("flag delayed projects failed", "err", err)
	}
	if _, err := w.DB.Exec(ctx, `DELETE FROM employee_sessions WHERE absolute_expires_at < now() - interval '1 day' OR (revoked_at IS NOT NULL AND revoked_at < now() - interval '7 days')`); err != nil {
		w.Log.Error("session cleanup failed", "err", err)
	}
	if _, err := w.DB.Exec(ctx, `DELETE FROM client_sessions WHERE expires_at < now() - interval '1 day'`); err != nil {
		w.Log.Error("client session cleanup failed", "err", err)
	}
}
