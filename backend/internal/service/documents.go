package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/models"
	"github.com/company/projectsystem/internal/repository"
)

type DocumentService struct{ *Deps }

// allowedTypes maps file extension → acceptable sniffed content types and the content type we store.
var allowedTypes = map[string]struct {
	sniffed []string
	stored  string
}{
	".pdf":  {[]string{"application/pdf"}, "application/pdf"},
	".jpg":  {[]string{"image/jpeg"}, "image/jpeg"},
	".jpeg": {[]string{"image/jpeg"}, "image/jpeg"},
	".png":  {[]string{"image/png"}, "image/png"},
	".webp": {[]string{"image/webp"}, "image/webp"},
	".gif":  {[]string{"image/gif"}, "image/gif"},
	".docx": {[]string{"application/zip"}, "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	".xlsx": {[]string{"application/zip"}, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	".pptx": {[]string{"application/zip"}, "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
	".doc":  {[]string{"application/octet-stream", "application/msword"}, "application/msword"},
	".xls":  {[]string{"application/octet-stream", "application/vnd.ms-excel"}, "application/vnd.ms-excel"},
	".txt":  {[]string{"text/plain; charset=utf-8", "text/plain; charset=utf-16le", "text/plain; charset=utf-16be"}, "text/plain"},
	".csv":  {[]string{"text/plain; charset=utf-8", "text/csv"}, "text/csv"},
	".dwg":  {[]string{"application/octet-stream"}, "application/acad"},
	".dxf":  {[]string{"text/plain; charset=utf-8", "application/octet-stream"}, "application/dxf"},
	".zip":  {[]string{"application/zip"}, "application/zip"},
}

type UploadInput struct {
	ProjectID     uuid.UUID
	Category      string
	Title         string
	Description   string
	PhaseID       *uuid.UUID
	TaskID        *uuid.UUID
	MilestoneID   *uuid.UUID
	ExpenseID     *uuid.UUID
	ClientVisible bool
	Filename      string
	Size          int64
	Body          io.Reader
}

// detectType validates the extension against an allow-list and the sniffed magic bytes.
func detectType(filename string, head []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	rule, ok := allowedTypes[ext]
	if !ok {
		return "", httpx.Unprocessable("UNSUPPORTED_FILE_TYPE", fmt.Sprintf("Files of type %q are not allowed", ext), nil)
	}
	sniffed := http.DetectContentType(head)
	if ext == ".dwg" && !bytes.HasPrefix(head, []byte("AC10")) {
		return "", httpx.Unprocessable("FILE_CONTENT_MISMATCH", "File content does not match a DWG drawing", nil)
	}
	for _, s := range rule.sniffed {
		if sniffed == s {
			return rule.stored, nil
		}
	}
	return "", httpx.Unprocessable("FILE_CONTENT_MISMATCH", fmt.Sprintf("File content (%s) does not match its extension %s", sniffed, ext), nil)
}

func (s *DocumentService) canSeeFinancial(pa *projectAccess) bool { return pa.CanManage }

func isFinancialDoc(d *models.Document) bool { return d.ExpenseID != nil || d.Category == "INVOICE" }

func (s *DocumentService) Upload(ctx context.Context, actor models.Actor, in UploadInput) (*models.Document, error) {
	pa, err := requireView(ctx, s.DB, actor, in.ProjectID)
	if err != nil {
		return nil, err
	}
	if pa.Archived {
		return nil, httpx.Conflict("Project is archived")
	}
	// Staff may only attach evidence to tasks assigned to them; it is always internal until a manager publishes it.
	if !pa.CanManage {
		if in.TaskID == nil {
			return nil, httpx.Forbidden("You can only upload evidence to tasks assigned to you")
		}
		t, err := repository.TaskByID(ctx, s.DB, *in.TaskID)
		if err != nil || t.ProjectID != in.ProjectID || t.AssigneeID == nil || *t.AssigneeID != actor.ID {
			return nil, httpx.Forbidden("You can only upload evidence to tasks assigned to you")
		}
		in.ClientVisible, in.ExpenseID, in.MilestoneID = false, nil, nil
		if in.Category == "INVOICE" || in.Category == "CONTRACT" {
			return nil, httpx.Forbidden("Only the project manager can upload contracts and invoices")
		}
	}
	if in.Size <= 0 {
		return nil, httpx.Unprocessable("VALIDATION_FAILED", "File is empty", map[string]any{"file": "is empty"})
	}
	if in.Size > s.Cfg.MaxUploadBytes {
		return nil, httpx.NewError(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", fmt.Sprintf("Files must be at most %d MB", s.Cfg.MaxUploadBytes/1024/1024))
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(in.Body, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	head = head[:n]
	ctype, err := detectType(in.Filename, head)
	if err != nil {
		return nil, err
	}
	isImage := strings.HasPrefix(ctype, "image/")
	if in.Category == "" {
		in.Category = "OTHER"
		if isImage {
			in.Category = "PHOTOGRAPH"
		}
	}
	v := httpx.NewValidator()
	v.OneOf("category", in.Category, models.DocumentCategories...)
	if in.Category == "PHOTOGRAPH" {
		v.Check(isImage, "category", "photographs must be JPEG, PNG, WebP or GIF images")
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		in.Title = strings.TrimSuffix(filepath.Base(in.Filename), filepath.Ext(in.Filename))
	}
	v.MaxLen("title", in.Title, 300)
	v.MaxLen("description", in.Description, 5000)
	if err := v.Err(); err != nil {
		return nil, err
	}
	if err := s.validateLinks(ctx, in.ProjectID, in.PhaseID, in.TaskID, in.MilestoneID, in.ExpenseID); err != nil {
		return nil, err
	}

	key := fmt.Sprintf("projects/%s/%s", in.ProjectID, uuid.New())
	hasher := sha256.New()
	body := io.TeeReader(io.MultiReader(bytes.NewReader(head), in.Body), hasher)
	counter := &countingReader{r: body}
	if err := s.Store.Put(ctx, key, counter, in.Size, ctype); err != nil {
		return nil, fmt.Errorf("store object: %w", err)
	}
	if counter.n != in.Size {
		_ = s.Store.Delete(ctx, key)
		return nil, httpx.BadRequest("Upload was incomplete")
	}
	d := &models.Document{ProjectID: in.ProjectID, PhaseID: in.PhaseID, TaskID: in.TaskID, MilestoneID: in.MilestoneID, ExpenseID: in.ExpenseID,
		Category: in.Category, Title: in.Title, Description: in.Description, OriginalFilename: sanitizeName(in.Filename), ContentType: ctype,
		SizeBytes: in.Size, StorageKey: key, ChecksumSHA256: hex.EncodeToString(hasher.Sum(nil)), ClientVisible: in.ClientVisible,
		UploadedBy: actor.ID, UploadedByName: actor.Name}
	if d.ClientVisible {
		now := s.now()
		d.PublishedAt = &now
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if err := repository.InsertDocument(ctx, tx, d); err != nil {
			return err
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "document.uploaded", EntityType: "document", EntityID: &d.ID, ProjectID: &d.ProjectID,
			After: map[string]any{"title": d.Title, "category": d.Category, "filename": d.OriginalFilename, "size": d.SizeBytes, "client_visible": d.ClientVisible, "task_id": d.TaskID}}); err != nil {
			return err
		}
		if d.ClientVisible {
			return enqueue(ctx, tx, EvtDocumentPublished, "document", &d.ID, &d.ProjectID, map[string]any{"title": d.Title, "is_image": isImage, "category": d.Category})
		}
		return nil
	})
	if err != nil {
		_ = s.Store.Delete(ctx, key) // compensate: no orphan objects
		return nil, err
	}
	return d, nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func sanitizeName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, n)
	if len(n) > 255 {
		n = n[len(n)-255:]
	}
	return n
}

func (s *DocumentService) validateLinks(ctx context.Context, projectID uuid.UUID, phaseID, taskID, milestoneID, expenseID *uuid.UUID) error {
	if phaseID != nil {
		if ph, err := repository.PhaseByID(ctx, s.DB, *phaseID); err != nil || ph.ProjectID != projectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid phase", map[string]any{"phase_id": "must belong to this project"})
		}
	}
	if taskID != nil {
		if t, err := repository.TaskByID(ctx, s.DB, *taskID); err != nil || t.ProjectID != projectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid task", map[string]any{"task_id": "must belong to this project"})
		}
	}
	if milestoneID != nil {
		if m, err := repository.MilestoneByID(ctx, s.DB, *milestoneID); err != nil || m.ProjectID != projectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid milestone", map[string]any{"milestone_id": "must belong to this project"})
		}
	}
	if expenseID != nil {
		if e, err := repository.ExpenseByID(ctx, s.DB, *expenseID); err != nil || e.ProjectID != projectID {
			return httpx.Unprocessable("VALIDATION_FAILED", "Invalid expense", map[string]any{"expense_id": "must belong to this project"})
		}
	}
	return nil
}

func (s *DocumentService) List(ctx context.Context, actor models.Actor, f repository.DocumentFilter) ([]models.Document, error) {
	pa, err := requireView(ctx, s.DB, actor, f.ProjectID)
	if err != nil {
		return nil, err
	}
	docs, err := repository.ListDocuments(ctx, s.DB, f)
	if err != nil {
		return nil, err
	}
	out := make([]models.Document, 0, len(docs))
	for _, d := range docs {
		if isFinancialDoc(&d) && !s.canSeeFinancial(pa) {
			continue
		}
		if d.IsImage() {
			if u, err := s.Store.PresignGet(ctx, d.StorageKey, 15*time.Minute, d.OriginalFilename, true); err == nil {
				d.PreviewURL = u
			}
		}
		out = append(out, d)
	}
	return out, nil
}

type DocumentUpdateInput struct {
	Title         *string    `json:"title"`
	Description   *string    `json:"description"`
	Category      *string    `json:"category"`
	ClientVisible *bool      `json:"client_visible"`
	PhaseID       *uuid.UUID `json:"phase_id"`
	TaskID        *uuid.UUID `json:"task_id"`
	MilestoneID   *uuid.UUID `json:"milestone_id"`
}

func (s *DocumentService) Update(ctx context.Context, actor models.Actor, id uuid.UUID, in DocumentUpdateInput) (*models.Document, error) {
	var out *models.Document
	err := s.tx(ctx, func(tx pgx.Tx) error {
		d, err := repository.DocumentByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Document")
		}
		if _, err := requireManage(ctx, tx, actor, d.ProjectID); err != nil {
			return err
		}
		before := map[string]any{"title": d.Title, "category": d.Category, "client_visible": d.ClientVisible}
		if in.Title != nil {
			d.Title = strings.TrimSpace(*in.Title)
		}
		if in.Description != nil {
			d.Description = *in.Description
		}
		if in.Category != nil {
			d.Category = *in.Category
		}
		if in.PhaseID != nil {
			d.PhaseID = in.PhaseID
		}
		if in.TaskID != nil {
			d.TaskID = in.TaskID
		}
		if in.MilestoneID != nil {
			d.MilestoneID = in.MilestoneID
		}
		v := httpx.NewValidator()
		v.Required("title", d.Title)
		v.OneOf("category", d.Category, models.DocumentCategories...)
		if d.Category == "PHOTOGRAPH" {
			v.Check(d.IsImage(), "category", "only images can be photographs")
		}
		if err := v.Err(); err != nil {
			return err
		}
		if err := s.validateLinks(ctx, d.ProjectID, in.PhaseID, in.TaskID, in.MilestoneID, nil); err != nil {
			return err
		}
		published := false
		if in.ClientVisible != nil && *in.ClientVisible != d.ClientVisible {
			d.ClientVisible = *in.ClientVisible
			if d.ClientVisible {
				now := s.now()
				d.PublishedAt, published = &now, true
			} else {
				d.PublishedAt = nil
			}
		}
		if err := repository.UpdateDocument(ctx, tx, d); err != nil {
			return err
		}
		action := "document.updated"
		if in.ClientVisible != nil && before["client_visible"] != d.ClientVisible {
			action = map[bool]string{true: "document.published", false: "document.unpublished"}[d.ClientVisible]
		}
		if err := writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: action, EntityType: "document", EntityID: &d.ID, ProjectID: &d.ProjectID, Before: before,
			After: map[string]any{"title": d.Title, "category": d.Category, "client_visible": d.ClientVisible}}); err != nil {
			return err
		}
		if published {
			if err := enqueue(ctx, tx, EvtDocumentPublished, "document", &d.ID, &d.ProjectID, map[string]any{"title": d.Title, "is_image": d.IsImage(), "category": d.Category}); err != nil {
				return err
			}
		}
		out = d
		return nil
	})
	return out, err
}

// Delete archives a document (soft delete). The stored object is retained for audit purposes.
func (s *DocumentService) Delete(ctx context.Context, actor models.Actor, id uuid.UUID) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		d, err := repository.DocumentByID(ctx, tx, id)
		if err != nil {
			return httpx.NotFound("Document")
		}
		if _, err := requireManage(ctx, tx, actor, d.ProjectID); err != nil {
			return err
		}
		if err := repository.SoftDeleteDocument(ctx, tx, id, actor.ID); err != nil {
			return err
		}
		return writeAudit(ctx, tx, auditEntry{Actor: &actor, Action: "document.deleted", EntityType: "document", EntityID: &id, ProjectID: &d.ProjectID,
			Before: map[string]any{"title": d.Title, "filename": d.OriginalFilename, "client_visible": d.ClientVisible}})
	})
}

// DownloadURL returns a short-lived presigned URL after checking permissions.
func (s *DocumentService) DownloadURL(ctx context.Context, actor models.Actor, id uuid.UUID, inline bool) (string, error) {
	d, err := repository.DocumentByID(ctx, s.DB, id)
	if err != nil {
		return "", httpx.NotFound("Document")
	}
	pa, err := requireView(ctx, s.DB, actor, d.ProjectID)
	if err != nil {
		return "", httpx.NotFound("Document")
	}
	if isFinancialDoc(d) && !s.canSeeFinancial(pa) {
		return "", httpx.NotFound("Document")
	}
	return s.Store.PresignGet(ctx, d.StorageKey, 5*time.Minute, d.OriginalFilename, inline && (d.IsImage() || d.ContentType == "application/pdf"))
}
