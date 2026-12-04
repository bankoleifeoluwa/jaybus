package service

import (
	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/models"
)

// ---------------------------------------------------------------------------
// Pure progress engine. See docs/ARCHITECTURE.md §4 for the rules.
// ---------------------------------------------------------------------------

type PTask struct {
	ID       uuid.UUID
	PhaseID  uuid.UUID
	ParentID *uuid.UUID
	Status   string
	Pct      int
	Weight   float64
	Start    models.Date
	End      models.Date
}

type PPhase struct {
	ID     uuid.UUID
	Weight float64
	Status string
	Start  *models.Date
	End    *models.Date
}

type ProgressResult struct {
	Project float64
	Phases  map[uuid.UUID]float64
	Tasks   map[uuid.UUID]float64 // effective progress of top-level tasks
	// Excluded explains the rule applied to excluded work (for transparency in the API).
	ExcludedTasks  int
	ExcludedPhases int
	TotalWeight    float64
}

type taskTree struct {
	top      []PTask
	children map[uuid.UUID][]PTask
}

func buildTree(tasks []PTask) map[uuid.UUID]*taskTree {
	byPhase := map[uuid.UUID]*taskTree{}
	get := func(id uuid.UUID) *taskTree {
		t, ok := byPhase[id]
		if !ok {
			t = &taskTree{children: map[uuid.UUID][]PTask{}}
			byPhase[id] = t
		}
		return t
	}
	for _, t := range tasks {
		tr := get(t.PhaseID)
		if t.ParentID == nil {
			tr.top = append(tr.top, t)
		} else {
			tr.children[*t.ParentID] = append(tr.children[*t.ParentID], t)
		}
	}
	return byPhase
}

func taskOwnPct(t PTask) float64 {
	if t.Status == models.TaskCompleted {
		return 100
	}
	return float64(t.Pct)
}

// weightedAvg returns Σ(w·v)/Σw and whether any weight existed.
func weightedAvg(items []PTask, value func(PTask) float64) (float64, float64, bool) {
	var num, den float64
	for _, it := range items {
		if it.Status == models.TaskCancelled || it.Weight <= 0 {
			continue
		}
		num += it.Weight * value(it)
		den += it.Weight
	}
	if den == 0 {
		return 0, 0, false
	}
	return num / den, den, true
}

// ComputeProgress computes weighted work-completion progress.
func ComputeProgress(phases []PPhase, tasks []PTask) ProgressResult {
	res := ProgressResult{Phases: map[uuid.UUID]float64{}, Tasks: map[uuid.UUID]float64{}}
	tree := buildTree(tasks)
	for _, t := range tasks {
		if t.Status == models.TaskCancelled {
			res.ExcludedTasks++
		}
	}
	var num, den float64
	for _, ph := range phases {
		tr := tree[ph.ID]
		var phasePct float64
		hasWork := false
		if tr != nil {
			effective := func(t PTask) float64 {
				if kids := tr.children[t.ID]; len(kids) > 0 {
					if v, _, ok := weightedAvg(kids, taskOwnPct); ok {
						if t.Status == models.TaskCompleted {
							return 100
						}
						return v
					}
				}
				return taskOwnPct(t)
			}
			for _, t := range tr.top {
				if t.Status != models.TaskCancelled {
					res.Tasks[t.ID] = round2(effective(t))
				}
			}
			phasePct, _, hasWork = weightedAvg(tr.top, effective)
		}
		if !hasWork {
			if ph.Status == "COMPLETED" {
				phasePct = 100
			} else {
				phasePct = 0
			}
		}
		res.Phases[ph.ID] = round2(phasePct)
		if ph.Status == "CANCELLED" || ph.Weight <= 0 {
			res.ExcludedPhases++
			continue
		}
		num += ph.Weight * phasePct
		den += ph.Weight
	}
	res.TotalWeight = den
	if den > 0 {
		res.Project = round2(clamp(num/den, 0, 100))
	}
	return res
}

// elapsedFraction returns how much of [start,end] (inclusive days) has elapsed by asOf (inclusive).
func elapsedFraction(start, end, asOf models.Date) float64 {
	if asOf.Before(start) {
		return 0
	}
	if !asOf.Before(end) {
		return 1
	}
	total := float64(start.DaysUntil(end) + 1)
	done := float64(start.DaysUntil(asOf) + 1)
	return done / total
}

// ComputePlannedProgress returns schedule-based planned progress (0–100) at asOf using the same hierarchy and weights.
func ComputePlannedProgress(phases []PPhase, tasks []PTask, asOf models.Date) float64 {
	tree := buildTree(tasks)
	var num, den float64
	for _, ph := range phases {
		if ph.Status == "CANCELLED" || ph.Weight <= 0 {
			continue
		}
		var planned float64
		hasWork := false
		if tr := tree[ph.ID]; tr != nil {
			value := func(t PTask) float64 {
				if kids := tr.children[t.ID]; len(kids) > 0 {
					if v, _, ok := weightedAvg(kids, func(k PTask) float64 { return 100 * elapsedFraction(k.Start, k.End, asOf) }); ok {
						return v
					}
				}
				return 100 * elapsedFraction(t.Start, t.End, asOf)
			}
			planned, _, hasWork = weightedAvg(tr.top, value)
		}
		if !hasWork && ph.Start != nil && ph.End != nil {
			planned, hasWork = 100*elapsedFraction(*ph.Start, *ph.End, asOf), true
		}
		num += ph.Weight * planned
		den += ph.Weight
	}
	if den == 0 {
		return 0
	}
	return round2(clamp(num/den, 0, 100))
}

// PublishedProgress applies a manager adjustment to calculated progress within [0,100].
func PublishedProgress(calculated, adjustment float64) float64 {
	return round2(clamp(calculated+adjustment, 0, 100))
}
