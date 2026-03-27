package services

import (
	"testing"
	"time"

	"github.com/tracker/internal/models"
	"github.com/tracker/internal/repository"
)

type fakeUserRepo struct {
	byID map[string]*models.User
}

func (r *fakeUserRepo) Create(user *models.User) error { return nil }
func (r *fakeUserRepo) GetByEmail(email string) (*models.User, error) {
	return nil, repository.ErrNotFound
}
func (r *fakeUserRepo) GetByID(id string) (*models.User, error) {
	u, ok := r.byID[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

type fakeProjectRepo struct {
	exists map[string]bool
}

func (r *fakeProjectRepo) Create(p *models.Project) error { return nil }
func (r *fakeProjectRepo) GetByID(id string) (*models.Project, error) {
	if r.exists[id] {
		return &models.Project{ID: id}, nil
	}
	return nil, repository.ErrNotFound
}
func (r *fakeProjectRepo) GetAll() ([]models.Project, error) { return nil, nil }
func (r *fakeProjectRepo) Update(p *models.Project) error     { return nil }
func (r *fakeProjectRepo) Delete(id string) error             { return nil }

type fakeTaskRepo struct {
	byID map[string]*models.Task
}

func (r *fakeTaskRepo) Create(t *models.Task) error {
	r.byID[t.ID] = t
	return nil
}
func (r *fakeTaskRepo) GetByID(id string) (*models.Task, error) {
	t, ok := r.byID[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return t, nil
}
func (r *fakeTaskRepo) GetByProjectID(projectID string, filter *models.TaskFilter) ([]models.Task, error) {
	return nil, nil
}
func (r *fakeTaskRepo) Update(t *models.Task) error {
	r.byID[t.ID] = t
	return nil
}
func (r *fakeTaskRepo) Delete(id string) error { delete(r.byID, id); return nil }

type fakeCommentRepo struct {
	byID map[string]*models.Comment
}

func (r *fakeCommentRepo) Create(c *models.Comment) error { r.byID[c.ID] = c; return nil }
func (r *fakeCommentRepo) GetByID(id string) (*models.Comment, error) {
	c, ok := r.byID[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return c, nil
}
func (r *fakeCommentRepo) GetByTaskID(taskID string) ([]models.Comment, error) { return nil, nil }
func (r *fakeCommentRepo) Delete(id string) error                              { delete(r.byID, id); return nil }

type fakeHistoryRepo struct {
	created []*models.TaskHistory
}

func (r *fakeHistoryRepo) Create(h *models.TaskHistory) error {
	r.created = append(r.created, h)
	return nil
}
func (r *fakeHistoryRepo) GetByTaskID(taskID string) ([]models.TaskHistory, error) { return nil, nil }

func TestIsValidStatusTransition_Table(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{"todo", "in_progress", true},
		{"in_progress", "todo", true},
		{"in_progress", "done", true},
		{"done", "in_progress", true},
		{"todo", "done", false},
		{"done", "todo", false},
	}

	for _, c := range cases {
		if got := isValidStatusTransition(c.from, c.to); got != c.want {
			t.Fatalf("transition %s -> %s: got %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func TestTaskCreate_RejectsPastDueDate(t *testing.T) {
	taskRepo := &fakeTaskRepo{byID: map[string]*models.Task{}}
	projectRepo := &fakeProjectRepo{exists: map[string]bool{"p1": true}}
	userRepo := &fakeUserRepo{byID: map[string]*models.User{}}
	historyRepo := &fakeHistoryRepo{}

	svc := NewTaskService(taskRepo, projectRepo, userRepo, historyRepo)

	past := time.Now().Add(-1 * time.Hour)
	_, err := svc.Create("p1", models.TaskCreate{Title: "t", DueDate: &past}, "u1")
	if err != ErrDueDateInPast {
		t.Fatalf("expected ErrDueDateInPast, got %v", err)
	}
}

func TestTaskUpdate_RejectsPastDueDate(t *testing.T) {
	taskRepo := &fakeTaskRepo{byID: map[string]*models.Task{
		"t1": {ID: "t1", ProjectID: "p1", Title: "t", Status: "todo", Priority: "medium"},
	}}
	projectRepo := &fakeProjectRepo{exists: map[string]bool{"p1": true}}
	userRepo := &fakeUserRepo{byID: map[string]*models.User{}}
	historyRepo := &fakeHistoryRepo{}

	svc := NewTaskService(taskRepo, projectRepo, userRepo, historyRepo)

	past := time.Now().Add(-1 * time.Hour)
	pastPtr := &past
	_, err := svc.Update("t1", models.TaskUpdate{DueDate: &pastPtr}, "u1")
	if err != ErrDueDateInPast {
		t.Fatalf("expected ErrDueDateInPast, got %v", err)
	}
}

func TestCommentDeleteRules_OnlyAuthorOrAdmin(t *testing.T) {
	commentRepo := &fakeCommentRepo{byID: map[string]*models.Comment{
		"c1": {ID: "c1", TaskID: "t1", AuthorID: "author"},
	}}
	taskRepo := &fakeTaskRepo{byID: map[string]*models.Task{"t1": {ID: "t1"}}}
	svc := NewCommentService(commentRepo, taskRepo)

	// other user, not admin
	if err := svc.Delete("c1", "other", false); err != ErrCommentDeleteDenied {
		t.Fatalf("expected ErrCommentDeleteDenied, got %v", err)
	}

	// author
	if err := svc.Delete("c1", "author", false); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestTaskUpdate_AssigneeChange_WritesHistory(t *testing.T) {
	assigneeOld := "u_old"
	taskRepo := &fakeTaskRepo{byID: map[string]*models.Task{
		"t1": {ID: "t1", ProjectID: "p1", Title: "t", Status: "todo", Priority: "medium", AssigneeID: &assigneeOld},
	}}
	projectRepo := &fakeProjectRepo{exists: map[string]bool{"p1": true}}
	userRepo := &fakeUserRepo{byID: map[string]*models.User{
		"u_new": {ID: "u_new"},
	}}
	historyRepo := &fakeHistoryRepo{}

	svc := NewTaskService(taskRepo, projectRepo, userRepo, historyRepo)

	assigneeNew := "u_new"
	assigneePtr := &assigneeNew
	update := models.TaskUpdate{AssigneeID: &assigneePtr}
	_, err := svc.Update("t1", update, "actor1")
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}

	found := false
	for _, h := range historyRepo.created {
		if h.TaskID == "t1" && h.Action == "assignee_changed" {
			found = true
			if h.OldValue == nil || h.NewValue == nil || *h.OldValue != "u_old" || *h.NewValue != "u_new" {
				t.Fatalf("unexpected history values: old=%v new=%v", h.OldValue, h.NewValue)
			}
		}
	}
	if !found {
		t.Fatalf("expected assignee_changed history entry, got %d entries", len(historyRepo.created))
	}
}