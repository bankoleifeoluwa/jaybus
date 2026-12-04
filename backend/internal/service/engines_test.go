package service

import (
	"testing"

	"github.com/google/uuid"

	"github.com/company/projectsystem/internal/models"
)

func d(s string) models.Date { return models.MustDate(s) }

func TestComputeProgress_SpecExample(t *testing.T) {
	ph := uuid.New()
	tasks := []PTask{
		{ID: uuid.New(), PhaseID: ph, Weight: 20, Pct: 100, Status: "COMPLETED"}, // site inspection
		{ID: uuid.New(), PhaseID: ph, Weight: 30, Pct: 100, Status: "IN_PROGRESS"},
		{ID: uuid.New(), PhaseID: ph, Weight: 20, Pct: 50, Status: "IN_PROGRESS"},
		{ID: uuid.New(), PhaseID: ph, Weight: 20, Pct: 0, Status: "TODO"},
		{ID: uuid.New(), PhaseID: ph, Weight: 10, Pct: 0, Status: "TODO"},
	}
	r := ComputeProgress([]PPhase{{ID: ph, Weight: 1}}, tasks)
	if r.Project != 60 {
		t.Fatalf("expected 60, got %v", r.Project)
	}
}

func TestComputeProgress_CancelledExcluded(t *testing.T) {
	ph := uuid.New()
	tasks := []PTask{
		{ID: uuid.New(), PhaseID: ph, Weight: 50, Pct: 100, Status: "COMPLETED"},
		{ID: uuid.New(), PhaseID: ph, Weight: 50, Pct: 0, Status: "CANCELLED"},
	}
	r := ComputeProgress([]PPhase{{ID: ph, Weight: 1}}, tasks)
	if r.Project != 100 {
		t.Fatalf("cancelled task should be excluded from denominator: got %v", r.Project)
	}
	if r.ExcludedTasks != 1 {
		t.Fatalf("expected 1 excluded task")
	}
}

func TestComputeProgress_PhaseWeightsAndEmptyPhase(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	tasks := []PTask{
		{ID: uuid.New(), PhaseID: a, Weight: 1, Pct: 100, Status: "COMPLETED"},
		{ID: uuid.New(), PhaseID: b, Weight: 1, Pct: 50, Status: "IN_PROGRESS"},
	}
	// a: 100% × 20, b: 50% × 30, c: empty (0%) × 50 → (2000+1500)/100 = 35
	r := ComputeProgress([]PPhase{{ID: a, Weight: 20}, {ID: b, Weight: 30}, {ID: c, Weight: 50}}, tasks)
	if r.Project != 35 {
		t.Fatalf("expected 35, got %v", r.Project)
	}
	// Zero-weight and cancelled phases are excluded.
	r = ComputeProgress([]PPhase{{ID: a, Weight: 20}, {ID: b, Weight: 0}, {ID: c, Weight: 50, Status: "CANCELLED"}}, tasks)
	if r.Project != 100 {
		t.Fatalf("expected 100, got %v", r.Project)
	}
}

func TestComputeProgress_NoWeightNoDivideByZero(t *testing.T) {
	r := ComputeProgress(nil, nil)
	if r.Project != 0 {
		t.Fatalf("expected 0")
	}
	ph := uuid.New()
	r = ComputeProgress([]PPhase{{ID: ph, Weight: 0}}, []PTask{{ID: uuid.New(), PhaseID: ph, Weight: 1, Pct: 80}})
	if r.Project != 0 {
		t.Fatalf("expected 0, got %v", r.Project)
	}
}

func TestComputeProgress_Subtasks(t *testing.T) {
	ph, parent := uuid.New(), uuid.New()
	tasks := []PTask{
		{ID: parent, PhaseID: ph, Weight: 50, Pct: 0, Status: "IN_PROGRESS"},
		{ID: uuid.New(), PhaseID: ph, ParentID: &parent, Weight: 1, Pct: 100},
		{ID: uuid.New(), PhaseID: ph, ParentID: &parent, Weight: 3, Pct: 0},
		{ID: uuid.New(), PhaseID: ph, Weight: 50, Pct: 50},
	}
	// parent effective = 25%; project = (50×25 + 50×50)/100 = 37.5
	r := ComputeProgress([]PPhase{{ID: ph, Weight: 1}}, tasks)
	if r.Project != 37.5 {
		t.Fatalf("expected 37.5, got %v", r.Project)
	}
	if r.Tasks[parent] != 25 {
		t.Fatalf("expected parent 25, got %v", r.Tasks[parent])
	}
}

func TestPublishedProgressClamped(t *testing.T) {
	if PublishedProgress(60, 5) != 65 || PublishedProgress(98, 5) != 100 || PublishedProgress(2, -5) != 0 {
		t.Fatal("unexpected published progress")
	}
}

func TestPlannedProgress(t *testing.T) {
	ph := uuid.New()
	tasks := []PTask{
		{ID: uuid.New(), PhaseID: ph, Weight: 1, Start: d("2026-01-01"), End: d("2026-01-10")},
		{ID: uuid.New(), PhaseID: ph, Weight: 1, Start: d("2026-01-11"), End: d("2026-01-20")},
	}
	phases := []PPhase{{ID: ph, Weight: 1}}
	if v := ComputePlannedProgress(phases, tasks, d("2025-12-31")); v != 0 {
		t.Fatalf("before start: %v", v)
	}
	if v := ComputePlannedProgress(phases, tasks, d("2026-01-05")); v != 25 {
		t.Fatalf("day 5 of 20: expected 25 got %v", v)
	}
	if v := ComputePlannedProgress(phases, tasks, d("2026-01-10")); v != 50 {
		t.Fatalf("expected 50 got %v", v)
	}
	if v := ComputePlannedProgress(phases, tasks, d("2026-02-01")); v != 100 {
		t.Fatalf("expected 100 got %v", v)
	}
}

func TestWouldCreateCycle(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	deps := []SDep{{PredecessorID: a, SuccessorID: b}, {PredecessorID: b, SuccessorID: c}}
	if !WouldCreateCycle(deps, c, a) {
		t.Fatal("c→a should create a cycle")
	}
	if WouldCreateCycle(deps, a, c) {
		t.Fatal("a→c is not a cycle")
	}
	if !WouldCreateCycle(deps, a, a) {
		t.Fatal("self dependency is a cycle")
	}
}

func TestValidateAndCascade(t *testing.T) {
	a := &STask{ID: uuid.New(), Title: "A", Start: d("2026-03-01"), End: d("2026-03-05"), Status: "TODO"}
	b := &STask{ID: uuid.New(), Title: "B", Start: d("2026-03-06"), End: d("2026-03-08"), Status: "TODO"}
	c := &STask{ID: uuid.New(), Title: "C", Start: d("2026-03-06"), End: d("2026-03-07"), Status: "TODO"}
	tasks := map[uuid.UUID]*STask{a.ID: a, b.ID: b, c.ID: c}
	deps := []SDep{
		{ID: uuid.New(), PredecessorID: a.ID, SuccessorID: b.ID, Type: "FS"},
		{ID: uuid.New(), PredecessorID: b.ID, SuccessorID: c.ID, Type: "FF", Lag: 1},
	}
	// C must end ≥ B.end + 1 = 03-09 → violation initially
	if v := Validate(tasks, deps); len(v) != 1 || v[0].TaskID != c.ID {
		t.Fatalf("expected one FF violation on C, got %+v", v)
	}
	// Move A later by 3 days and cascade.
	a.Start, a.End = d("2026-03-04"), d("2026-03-08")
	moved, err := Cascade(tasks, deps)
	if err != nil {
		t.Fatal(err)
	}
	if b.Start != d("2026-03-09") || b.End != d("2026-03-11") {
		t.Fatalf("B should shift to 03-09..03-11, got %s..%s", b.Start, b.End)
	}
	if c.End != d("2026-03-12") || c.Start != d("2026-03-11") {
		t.Fatalf("C should end 03-12 keeping 2-day duration, got %s..%s", c.Start, c.End)
	}
	if !moved[b.ID] || !moved[c.ID] {
		t.Fatal("B and C should be reported moved")
	}
	if v := Validate(tasks, deps); len(v) != 0 {
		t.Fatalf("expected no violations after cascade: %+v", v)
	}
}

func TestCascadeSSAndSFAndFrozen(t *testing.T) {
	p := &STask{ID: uuid.New(), Title: "P", Start: d("2026-05-10"), End: d("2026-05-12")}
	ss := &STask{ID: uuid.New(), Title: "SS", Start: d("2026-05-01"), End: d("2026-05-03")}
	sf := &STask{ID: uuid.New(), Title: "SF", Start: d("2026-05-01"), End: d("2026-05-02")}
	done := &STask{ID: uuid.New(), Title: "Done", Start: d("2026-05-01"), End: d("2026-05-02"), Status: models.TaskCompleted}
	tasks := map[uuid.UUID]*STask{p.ID: p, ss.ID: ss, sf.ID: sf, done.ID: done}
	deps := []SDep{
		{PredecessorID: p.ID, SuccessorID: ss.ID, Type: "SS", Lag: 2},
		{PredecessorID: p.ID, SuccessorID: sf.ID, Type: "SF"},
		{PredecessorID: p.ID, SuccessorID: done.ID, Type: "FS"},
	}
	if _, err := Cascade(tasks, deps); err != nil {
		t.Fatal(err)
	}
	if ss.Start != d("2026-05-12") || ss.End != d("2026-05-14") {
		t.Fatalf("SS wrong: %s..%s", ss.Start, ss.End)
	}
	if sf.End != d("2026-05-10") || sf.Start != d("2026-05-09") {
		t.Fatalf("SF wrong: %s..%s", sf.Start, sf.End)
	}
	if done.Start != d("2026-05-01") {
		t.Fatal("completed task must not move")
	}
}

func TestCascadeExpandsParent(t *testing.T) {
	parent := &STask{ID: uuid.New(), Title: "Parent", Start: d("2026-01-01"), End: d("2026-01-10")}
	pred := &STask{ID: uuid.New(), Title: "Pred", Start: d("2026-01-01"), End: d("2026-01-09")}
	child := &STask{ID: uuid.New(), Title: "Child", ParentID: &parent.ID, Start: d("2026-01-05"), End: d("2026-01-06")}
	tasks := map[uuid.UUID]*STask{parent.ID: parent, pred.ID: pred, child.ID: child}
	deps := []SDep{{PredecessorID: pred.ID, SuccessorID: child.ID, Type: "FS"}}
	if _, err := Cascade(tasks, deps); err != nil {
		t.Fatal(err)
	}
	if parent.End != d("2026-01-11") {
		t.Fatalf("parent should extend to 01-11, got %s", parent.End)
	}
	if v := Validate(tasks, deps); len(v) != 0 {
		t.Fatalf("unexpected violations %+v", v)
	}
}

func TestForecastCompletion(t *testing.T) {
	today := d("2026-06-15")
	tasks := []models.Task{
		{Status: models.TaskCompleted, DueDate: d("2026-06-01"), ActualCompletionDate: ptr(d("2026-06-03"))},
		{Status: models.TaskInProgress, DueDate: d("2026-06-10")}, // overdue → today
		{Status: models.TaskCancelled, DueDate: d("2026-12-01")},
	}
	if f := ForecastCompletion(tasks, today, d("2026-01-01")); f != today {
		t.Fatalf("expected today, got %s", f)
	}
}
