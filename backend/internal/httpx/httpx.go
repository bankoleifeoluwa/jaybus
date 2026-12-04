// Package httpx contains HTTP helpers shared by handlers: JSON envelopes, errors, pagination and validation.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/database"
)

// Error is an application error with an HTTP status and a stable machine-readable code.
type Error struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func NewError(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

var (
	ErrUnauthorized = NewError(http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required")
	ErrForbidden    = NewError(http.StatusForbidden, "FORBIDDEN", "You do not have permission to perform this action")
	ErrNotFound     = NewError(http.StatusNotFound, "NOT_FOUND", "Resource not found")
)

func NotFound(what string) *Error {
	return NewError(http.StatusNotFound, "NOT_FOUND", what+" not found")
}

func Forbidden(msg string) *Error { return NewError(http.StatusForbidden, "FORBIDDEN", msg) }

func Conflict(msg string) *Error { return NewError(http.StatusConflict, "CONFLICT", msg) }

func BadRequest(msg string) *Error { return NewError(http.StatusBadRequest, "BAD_REQUEST", msg) }

func Unprocessable(code, msg string, details map[string]any) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: code, Message: msg, Details: details}
}

// Envelope types
type listMeta struct {
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	Total    int `json:"total"`
}

func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func OK(w http.ResponseWriter, data any) {
	WriteJSON(w, http.StatusOK, map[string]any{"data": data})
}

func Created(w http.ResponseWriter, data any) {
	WriteJSON(w, http.StatusCreated, map[string]any{"data": data})
}

func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

func List(w http.ResponseWriter, data any, p Page, total int) {
	WriteJSON(w, http.StatusOK, map[string]any{"data": data, "meta": listMeta{Page: p.Page, PageSize: p.Size, Total: total}})
}

// WriteError maps any error to the error envelope. Unknown errors become 500 without leaking internals.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var appErr *Error
	switch {
	case errors.As(err, &appErr):
	case errors.Is(err, pgx.ErrNoRows):
		appErr = ErrNotFound
	case database.IsUniqueViolation(err):
		appErr = Conflict("A record with these values already exists")
	case database.IsForeignKeyViolation(err):
		appErr = Unprocessable("INVALID_REFERENCE", "A referenced record does not exist", nil)
	case database.IsCheckViolation(err):
		appErr = Unprocessable("CONSTRAINT_VIOLATION", "The supplied values violate a data constraint", nil)
	default:
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			appErr = NewError(http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "Request body is too large")
			break
		}
		slog.ErrorContext(r.Context(), "unhandled error", "err", err, "path", r.URL.Path, "method", r.Method)
		appErr = NewError(http.StatusInternalServerError, "INTERNAL", "An unexpected error occurred")
	}
	WriteJSON(w, appErr.Status, map[string]any{"error": appErr})
}

// DecodeJSON decodes a JSON body (max 1 MiB) into v.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return BadRequest("Request body is required")
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		return BadRequest("Malformed JSON: " + err.Error())
	}
	return nil
}

// URLUUID parses a UUID path parameter.
func URLUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, NotFound("Resource")
	}
	return id, nil
}

// QueryUUID parses an optional UUID query parameter.
func QueryUUID(r *http.Request, name string) (*uuid.UUID, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return nil, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return nil, BadRequest(fmt.Sprintf("%s must be a UUID", name))
	}
	return &id, nil
}

// Page holds pagination parameters.
type Page struct {
	Page int
	Size int
}

func (p Page) Offset() int { return (p.Page - 1) * p.Size }

func ParsePage(r *http.Request) Page {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("page_size"))
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 25
	}
	if size > 200 {
		size = 200
	}
	return Page{Page: page, Size: size}
}

// Validator accumulates field errors.
type Validator struct{ errs map[string]any }

func NewValidator() *Validator { return &Validator{errs: map[string]any{}} }

func (v *Validator) Check(ok bool, field, msg string) {
	if !ok {
		if _, exists := v.errs[field]; !exists {
			v.errs[field] = msg
		}
	}
}

func (v *Validator) Required(field, value string) {
	v.Check(strings.TrimSpace(value) != "", field, "is required")
}

func (v *Validator) MaxLen(field, value string, n int) {
	v.Check(len(value) <= n, field, fmt.Sprintf("must be at most %d characters", n))
}

func (v *Validator) Email(field, value string) {
	if value == "" {
		return
	}
	_, err := mail.ParseAddress(value)
	v.Check(err == nil && strings.Contains(value, "@") && !strings.ContainsAny(value, " <>"), field, "must be a valid email address")
}

func (v *Validator) OneOf(field, value string, allowed ...string) {
	for _, a := range allowed {
		if value == a {
			return
		}
	}
	v.Check(false, field, "must be one of "+strings.Join(allowed, ", "))
}

func (v *Validator) Valid() bool { return len(v.errs) == 0 }

func (v *Validator) Err() error {
	if v.Valid() {
		return nil
	}
	return Unprocessable("VALIDATION_FAILED", "One or more fields are invalid", v.errs)
}
