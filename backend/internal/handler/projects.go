package handler

import (
	"net/http"

	"github.com/company/projectsystem/internal/httpx"
	"github.com/company/projectsystem/internal/repository"
	"github.com/company/projectsystem/internal/service"
)

func (h *Handler) ListProjects(w http.ResponseWriter, r *http.Request) error {
	p := httpx.ParsePage(r)
	f := repository.ProjectFilter{Status: qList(r, "status"), Priority: r.URL.Query().Get("priority"), Search: r.URL.Query().Get("search"),
		Limit: p.Size, Offset: p.Offset()}
	if v := qBool(r, "include_archived"); v != nil {
		f.IncludeArchived = *v
	}
	var err error
	if f.ClientID, err = httpx.QueryUUID(r, "client_id"); err != nil {
		return err
	}
	if f.ManagerID, err = httpx.QueryUUID(r, "manager_id"); err != nil {
		return err
	}
	if f.From, err = qDate(r, "from"); err != nil {
		return err
	}
	if f.To, err = qDate(r, "to"); err != nil {
		return err
	}
	items, total, err := h.Svc.Projects.List(r.Context(), actor(r), f)
	if err != nil {
		return err
	}
	httpx.List(w, items, p, total)
	return nil
}

func (h *Handler) CreateProject(w http.ResponseWriter, r *http.Request) error {
	var in service.ProjectInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	p, err := h.Svc.Projects.Create(r.Context(), actor(r), in)
	if err != nil {
		return err
	}
	httpx.Created(w, p)
	return nil
}

func (h *Handler) GetProject(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	p, pa, err := h.Svc.Projects.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"project": p, "permissions": map[string]bool{"manage": pa.CanManage && !pa.Archived, "finance": pa.CanManage, "archive": pa.CanManage}})
	return nil
}

func (h *Handler) UpdateProject(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ProjectInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	p, err := h.Svc.Projects.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, p)
	return nil
}

func (h *Handler) Archive(archived bool) func(w http.ResponseWriter, r *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := httpx.URLUUID(r, "id")
		if err != nil {
			return err
		}
		p, err := h.Svc.Projects.SetArchived(r.Context(), actor(r), id, archived)
		if err != nil {
			return err
		}
		httpx.OK(w, p)
		return nil
	}
}

func (h *Handler) ProjectOverview(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	ov, err := h.Svc.Projects.Overview(r.Context(), actor(r), id, h.Svc.Expenses)
	if err != nil {
		return err
	}
	httpx.OK(w, ov)
	return nil
}

func (h *Handler) ProjectActivity(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	p := httpx.ParsePage(r)
	items, total, err := h.Svc.Projects.Activity(r.Context(), actor(r), id, p)
	if err != nil {
		return err
	}
	httpx.List(w, items, p, total)
	return nil
}

func (h *Handler) ListMembers(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	m, err := h.Svc.Projects.Members(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, m)
	return nil
}

func (h *Handler) PutMember(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	uid, err := httpx.URLUUID(r, "userId")
	if err != nil {
		return err
	}
	var in struct {
		ProjectRole string `json:"project_role"`
	}
	if r.ContentLength > 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	m, err := h.Svc.Projects.AddMember(r.Context(), actor(r), id, uid, in.ProjectRole)
	if err != nil {
		return err
	}
	httpx.OK(w, m)
	return nil
}

func (h *Handler) DeleteMember(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	uid, err := httpx.URLUUID(r, "userId")
	if err != nil {
		return err
	}
	if err := h.Svc.Projects.RemoveMember(r.Context(), actor(r), id, uid); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ---- Phases ----

func (h *Handler) ListPhases(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	ps, err := h.Svc.Phases.List(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, ps)
	return nil
}

func (h *Handler) CreatePhase(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.PhaseInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	p, err := h.Svc.Phases.Create(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, p)
	return nil
}

func (h *Handler) UpdatePhase(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.PhaseInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	p, err := h.Svc.Phases.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, p)
	return nil
}

func (h *Handler) DeletePhase(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Svc.Phases.Delete(r.Context(), actor(r), id); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

// ---- Tasks ----

func (h *Handler) ListTasks(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	tasks, deps, err := h.Svc.Tasks.List(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"data": tasks, "dependencies": deps})
	return nil
}

func (h *Handler) MyTasks(w http.ResponseWriter, r *http.Request) error {
	all := qBool(r, "include_done")
	tasks, err := h.Svc.Tasks.Mine(r.Context(), actor(r), all != nil && *all)
	if err != nil {
		return err
	}
	httpx.OK(w, tasks)
	return nil
}

func (h *Handler) CreateTask(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.TaskInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := h.Svc.Tasks.Create(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, t)
	return nil
}

func (h *Handler) GetTask(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	t, err := h.Svc.Tasks.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, t)
	return nil
}

func (h *Handler) UpdateTask(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.TaskInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := h.Svc.Tasks.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, t)
	return nil
}

func (h *Handler) AddDependency(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.DependencyInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	d, err := h.Svc.Tasks.AddDependency(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, d)
	return nil
}

func (h *Handler) DeleteDependency(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	if err := h.Svc.Tasks.DeleteDependency(r.Context(), actor(r), id); err != nil {
		return err
	}
	httpx.NoContent(w)
	return nil
}

func (h *Handler) ListComments(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	c, err := h.Svc.Tasks.Comments(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, c)
	return nil
}

func (h *Handler) AddComment(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Body string `json:"body"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := h.Svc.Tasks.AddComment(r.Context(), actor(r), id, in.Body)
	if err != nil {
		return err
	}
	httpx.Created(w, c)
	return nil
}

// ---- Schedule, progress, baselines ----

func (h *Handler) GetSchedule(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	s, err := h.Svc.Schedule.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, s)
	return nil
}

func (h *Handler) PatchSchedule(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.ScheduleChangeInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	changes, err := h.Svc.Schedule.Apply(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	s, err := h.Svc.Schedule.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, map[string]any{"applied": changes, "schedule": s})
	return nil
}

func (h *Handler) GetProgress(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	v, err := h.Svc.Progress.Get(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, v)
	return nil
}

func (h *Handler) ListAdjustments(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	a, err := h.Svc.Progress.ListAdjustments(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, a)
	return nil
}

func (h *Handler) CreateAdjustment(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.AdjustmentInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	a, err := h.Svc.Progress.CreateAdjustment(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, a)
	return nil
}

func (h *Handler) ReverseAdjustment(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	a, err := h.Svc.Progress.ReverseAdjustment(r.Context(), actor(r), id, in.Reason)
	if err != nil {
		return err
	}
	httpx.OK(w, a)
	return nil
}

func (h *Handler) GetBaseline(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	b, err := h.Svc.Baselines.Current(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, b)
	return nil
}

func (h *Handler) ListBaselines(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	b, err := h.Svc.Baselines.History(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, b)
	return nil
}

func (h *Handler) CreateBaseline(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	b, err := h.Svc.Baselines.Create(r.Context(), actor(r), id, in.Reason)
	if err != nil {
		return err
	}
	httpx.Created(w, b)
	return nil
}

// ---- Milestones ----

func (h *Handler) ListMilestones(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	ms, err := h.Svc.Milestones.List(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, ms)
	return nil
}

func (h *Handler) CreateMilestone(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.MilestoneInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	m, err := h.Svc.Milestones.Create(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.Created(w, m)
	return nil
}

func (h *Handler) UpdateMilestone(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	var in service.MilestoneInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	m, err := h.Svc.Milestones.Update(r.Context(), actor(r), id, in)
	if err != nil {
		return err
	}
	httpx.OK(w, m)
	return nil
}

func (h *Handler) MilestoneApprovals(w http.ResponseWriter, r *http.Request) error {
	id, err := httpx.URLUUID(r, "id")
	if err != nil {
		return err
	}
	a, err := h.Svc.Milestones.Approvals(r.Context(), actor(r), id)
	if err != nil {
		return err
	}
	httpx.OK(w, a)
	return nil
}
