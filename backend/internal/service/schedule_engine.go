package service

import (
	"fmt"
	"sort"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/models"
)

// ---------------------------------------------------------------------------
// Pure scheduling engine. Dates are inclusive calendar days.
//   FS: S.start ≥ P.end + 1 + lag     SS: S.start ≥ P.start + lag
//   FF: S.end   ≥ P.end + lag         SF: S.end   ≥ P.start + lag
// Completed and cancelled tasks are historical facts: they are never moved and
// constraints whose successor is completed/cancelled (or predecessor cancelled) are ignored.
// ---------------------------------------------------------------------------

type STask struct {
	ID       uuid.UUID
	ParentID *uuid.UUID
	Title    string
	Start    models.Date
	End      models.Date
	Status   string
}

func (t *STask) frozen() bool { return t.Status == models.TaskCompleted || t.Status == models.TaskCancelled }

type SDep struct {
	ID            uuid.UUID
	PredecessorID uuid.UUID
	SuccessorID   uuid.UUID
	Type          string
	Lag           int
}

type Violation struct {
	DependencyID  *uuid.UUID `json:"dependency_id,omitempty"`
	TaskID        uuid.UUID  `json:"task_id"`
	RelatedTaskID *uuid.UUID `json:"related_task_id,omitempty"`
	Kind          string     `json:"kind"`
	Message       string     `json:"message"`
}

// WouldCreateCycle reports whether adding pred→succ creates a cycle (i.e. succ already reaches pred).
func WouldCreateCycle(deps []SDep, pred, succ uuid.UUID) bool {
	if pred == succ {
		return true
	}
	adj := map[uuid.UUID][]uuid.UUID{}
	for _, d := range deps {
		adj[d.PredecessorID] = append(adj[d.PredecessorID], d.SuccessorID)
	}
	seen := map[uuid.UUID]bool{}
	stack := []uuid.UUID{succ}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == pred {
			return true
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, adj[n]...)
	}
	return false
}

// requiredBounds returns the minimum start and minimum end a successor must satisfy for one dependency.
func requiredBounds(p *STask, d SDep) (minStart, minEnd *models.Date) {
	switch d.Type {
	case "FS":
		v := p.End.AddDays(1 + d.Lag)
		return &v, nil
	case "SS":
		v := p.Start.AddDays(d.Lag)
		return &v, nil
	case "FF":
		v := p.End.AddDays(d.Lag)
		return nil, &v
	case "SF":
		v := p.Start.AddDays(d.Lag)
		return nil, &v
	}
	return nil, nil
}

func depApplies(tasks map[uuid.UUID]*STask, d SDep) (*STask, *STask, bool) {
	p, s := tasks[d.PredecessorID], tasks[d.SuccessorID]
	if p == nil || s == nil || s.frozen() || p.Status == models.TaskCancelled {
		return p, s, false
	}
	return p, s, true
}

// Validate returns all scheduling violations (dependency constraints and parent containment).
func Validate(tasks map[uuid.UUID]*STask, deps []SDep) []Violation {
	var out []Violation
	for _, t := range tasks {
		if t.End.Before(t.Start) {
			out = append(out, Violation{TaskID: t.ID, Kind: "INVALID_RANGE", Message: fmt.Sprintf("%q ends before it starts", t.Title)})
		}
		if t.ParentID != nil && t.Status != models.TaskCancelled {
			if p := tasks[*t.ParentID]; p != nil && (t.Start.Before(p.Start) || t.End.After(p.End)) {
				out = append(out, Violation{TaskID: t.ID, RelatedTaskID: &p.ID, Kind: "OUTSIDE_PARENT",
					Message: fmt.Sprintf("Subtask %q (%s–%s) must lie within parent %q (%s–%s)", t.Title, t.Start, t.End, p.Title, p.Start, p.End)})
			}
		}
	}
	for _, d := range deps {
		p, s, ok := depApplies(tasks, d)
		if !ok {
			continue
		}
		minStart, minEnd := requiredBounds(p, d)
		if (minStart != nil && s.Start.Before(*minStart)) || (minEnd != nil && s.End.Before(*minEnd)) {
			id, pid := d.ID, p.ID
			req := ""
			if minStart != nil {
				req = "start on or after " + minStart.String()
			} else {
				req = "finish on or after " + minEnd.String()
			}
			out = append(out, Violation{DependencyID: &id, TaskID: s.ID, RelatedTaskID: &pid, Kind: "DEPENDENCY_" + d.Type,
				Message: fmt.Sprintf("%q must %s because of %s dependency on %q", s.Title, req, d.Type, p.Title)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Message < out[j].Message })
	return out
}

// Cascade pushes successors (and parents) forward until all constraints hold. It never moves a task earlier and
// preserves durations. Returns the IDs of tasks whose dates changed (excluding none of the inputs).
func Cascade(tasks map[uuid.UUID]*STask, deps []SDep) (map[uuid.UUID]bool, error) {
	moved := map[uuid.UUID]bool{}
	maxIter := 4*len(tasks) + 10
	for iter := 0; ; iter++ {
		if iter > maxIter {
			return moved, fmt.Errorf("schedule did not converge; check for conflicting constraints")
		}
		changed := false
		for _, d := range deps {
			p, s, ok := depApplies(tasks, d)
			if !ok {
				continue
			}
			minStart, minEnd := requiredBounds(p, d)
			shift := 0
			if minStart != nil && s.Start.Before(*minStart) {
				shift = s.Start.DaysUntil(*minStart)
			}
			if minEnd != nil && s.End.Before(*minEnd) {
				if n := s.End.DaysUntil(*minEnd); n > shift {
					shift = n
				}
			}
			if shift > 0 {
				s.Start, s.End = s.Start.AddDays(shift), s.End.AddDays(shift)
				moved[s.ID], changed = true, true
			}
		}
		// Parents expand to contain their subtasks.
		for _, t := range tasks {
			if t.ParentID == nil || t.Status == models.TaskCancelled {
				continue
			}
			p := tasks[*t.ParentID]
			if p == nil || p.frozen() {
				continue
			}
			if t.End.After(p.End) {
				p.End, moved[p.ID], changed = t.End, true, true
			}
			if t.Start.Before(p.Start) {
				p.Start, moved[p.ID], changed = t.Start, true, true
			}
		}
		if !changed {
			return moved, nil
		}
	}
}

// ForecastCompletion returns the forecast finish: the latest of actual completion dates and, for open tasks,
// the later of the due date and today when overdue.
func ForecastCompletion(tasks []models.Task, today models.Date, fallback models.Date) models.Date {
	var out *models.Date
	for i := range tasks {
		t := &tasks[i]
		var d models.Date
		switch t.Status {
		case models.TaskCancelled:
			continue
		case models.TaskCompleted:
			if t.ActualCompletionDate != nil {
				d = *t.ActualCompletionDate
			} else {
				d = t.DueDate
			}
		default:
			d = t.DueDate
			if d.Before(today) {
				d = today
			}
		}
		if out == nil || d.After(*out) {
			v := d
			out = &v
		}
	}
	if out == nil {
		return fallback
	}
	return *out
}
