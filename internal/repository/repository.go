package repository

import (
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/tracker/internal/models"
)

var ErrNotFound = errors.New("not found")

func Init(db *sqlx.DB) *Repositories {
	return &Repositories{
		User:    &userRepo{db: db},
		Project: &projectRepo{db: db},
		Task:    &taskRepo{db: db},
		Comment: &commentRepo{db: db},
		History: &historyRepo{db: db},
	}
}

type Repositories struct {
	User    UserRepository
	Project ProjectRepository
	Task    TaskRepository
	Comment CommentRepository
	History TaskHistoryRepository
}

// ========== USER REPOSITORY ==========

type UserRepository interface {
	Create(user *models.User) error
	GetByEmail(email string) (*models.User, error)
	GetByID(id string) (*models.User, error)
}

type userRepo struct{ db *sqlx.DB }

func (r *userRepo) Create(user *models.User) error {
	_, err := r.db.Exec(`INSERT INTO users (id, email, password_hash, name, role) VALUES ($1, $2, $3, $4, $5)`,
		user.ID, user.Email, user.PasswordHash, user.Name, user.Role)
	if err != nil && isUniqueViolation(err) {
		return errors.New("already exists")
	}
	return err
}

func (r *userRepo) GetByEmail(email string) (*models.User, error) {
	var u models.User
	err := r.db.Get(&u, `SELECT * FROM users WHERE email = $1`, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

func (r *userRepo) GetByID(id string) (*models.User, error) {
	var u models.User
	err := r.db.Get(&u, `SELECT * FROM users WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &u, nil
}

// ========== PROJECT REPOSITORY ==========

type ProjectRepository interface {
	Create(p *models.Project) error
	GetByID(id string) (*models.Project, error)
	GetAll() ([]models.Project, error)
	Update(p *models.Project) error
	Delete(id string) error
}

type projectRepo struct{ db *sqlx.DB }

func (r *projectRepo) Create(p *models.Project) error {
	_, err := r.db.Exec(`INSERT INTO projects (id, name, description, owner_id) VALUES ($1, $2, $3, $4)`,
		p.ID, p.Name, p.Description, p.OwnerID)
	return err
}

func (r *projectRepo) GetByID(id string) (*models.Project, error) {
	var p models.Project
	err := r.db.Get(&p, `SELECT * FROM projects WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}

func (r *projectRepo) GetAll() ([]models.Project, error) {
	var ps []models.Project
	err := r.db.Select(&ps, `SELECT * FROM projects ORDER BY created_at DESC`)
	return ps, err
}

func (r *projectRepo) Update(p *models.Project) error {
	_, err := r.db.Exec(`UPDATE projects SET name = $1, description = $2, updated_at = $3 WHERE id = $4`,
		p.Name, p.Description, time.Now(), p.ID)
	return err
}

func (r *projectRepo) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM projects WHERE id = $1`, id)
	return err
}

// ========== TASK REPOSITORY ==========

type TaskRepository interface {
	Create(t *models.Task) error
	GetByID(id string) (*models.Task, error)
	GetByProjectID(projectID string, filter *models.TaskFilter) ([]models.Task, error)
	Update(t *models.Task) error
	Delete(id string) error
}

type taskRepo struct{ db *sqlx.DB }

func (r *taskRepo) Create(t *models.Task) error {
	_, err := r.db.Exec(`INSERT INTO tasks (id, project_id, title, description, status, priority, assignee_id, due_date) 
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		t.ID, t.ProjectID, t.Title, t.Description, t.Status, t.Priority, t.AssigneeID, t.DueDate)
	return err
}

func (r *taskRepo) GetByID(id string) (*models.Task, error) {
	var t models.Task
	err := r.db.Get(&t, `SELECT * FROM tasks WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &t, nil
}

func (r *taskRepo) GetByProjectID(projectID string, filter *models.TaskFilter) ([]models.Task, error) {
	query := `SELECT * FROM tasks WHERE project_id = $1`
	args := []interface{}{projectID}
	idx := 2

	if filter != nil {
		if filter.Status != nil {
			query += ` AND status = $` + strconv.Itoa(idx)
			args = append(args, filter.Status)
			idx++
		}
		if filter.Priority != nil {
			query += ` AND priority = $` + strconv.Itoa(idx)
			args = append(args, filter.Priority)
			idx++
		}
		if filter.AssigneeID != nil {
			query += ` AND assignee_id = $` + strconv.Itoa(idx)
			args = append(args, filter.AssigneeID)
			idx++
		}
		if filter.DueDateBefore != nil {
			query += ` AND due_date <= $` + strconv.Itoa(idx)
			args = append(args, filter.DueDateBefore)
			idx++
		}
		if filter.DueDateAfter != nil {
			query += ` AND due_date >= $` + strconv.Itoa(idx)
			args = append(args, filter.DueDateAfter)
			idx++
		}
		if filter.Search != "" {
			query += ` AND title ILIKE $` + strconv.Itoa(idx)
			args = append(args, "%"+filter.Search+"%")
			idx++
		}
	}

	query += ` ORDER BY created_at DESC`

	if filter != nil && filter.Limit > 0 {
		query += ` LIMIT $` + strconv.Itoa(idx)
		args = append(args, filter.Limit)
		idx++
		if filter.Offset > 0 {
			query += ` OFFSET $` + strconv.Itoa(idx)
			args = append(args, filter.Offset)
		}
	}

	var ts []models.Task
	err := r.db.Select(&ts, query, args...)
	return ts, err
}

func (r *taskRepo) Update(t *models.Task) error {
	_, err := r.db.Exec(`UPDATE tasks SET title = $1, description = $2, status = $3, priority = $4, 
		assignee_id = $5, due_date = $6, updated_at = $7 WHERE id = $8`,
		t.Title, t.Description, t.Status, t.Priority, t.AssigneeID, t.DueDate, time.Now(), t.ID)
	return err
}

func (r *taskRepo) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM tasks WHERE id = $1`, id)
	return err
}

// ========== COMMENT REPOSITORY ==========

type CommentRepository interface {
	Create(c *models.Comment) error
	GetByID(id string) (*models.Comment, error)
	GetByTaskID(taskID string) ([]models.Comment, error)
	Delete(id string) error
}

type commentRepo struct{ db *sqlx.DB }

func (r *commentRepo) Create(c *models.Comment) error {
	_, err := r.db.Exec(`INSERT INTO comments (id, task_id, author_id, content) VALUES ($1, $2, $3, $4)`,
		c.ID, c.TaskID, c.AuthorID, c.Content)
	return err
}

func (r *commentRepo) GetByID(id string) (*models.Comment, error) {
	var c models.Comment
	err := r.db.Get(&c, `SELECT * FROM comments WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &c, nil
}

func (r *commentRepo) GetByTaskID(taskID string) ([]models.Comment, error) {
	var cs []models.Comment
	err := r.db.Select(&cs, `SELECT * FROM comments WHERE task_id = $1 ORDER BY created_at ASC`, taskID)
	return cs, err
}

func (r *commentRepo) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM comments WHERE id = $1`, id)
	return err
}

// ========== HISTORY REPOSITORY ==========

type TaskHistoryRepository interface {
	Create(h *models.TaskHistory) error
	GetByTaskID(taskID string) ([]models.TaskHistory, error)
}

type historyRepo struct{ db *sqlx.DB }

func (r *historyRepo) Create(h *models.TaskHistory) error {
	_, err := r.db.Exec(`INSERT INTO task_history (id, task_id, user_id, action, old_value, new_value) 
		VALUES ($1, $2, $3, $4, $5, $6)`,
		h.ID, h.TaskID, h.UserID, h.Action, h.OldValue, h.NewValue)
	return err
}

func (r *historyRepo) GetByTaskID(taskID string) ([]models.TaskHistory, error) {
	var hs []models.TaskHistory
	err := r.db.Select(&hs, `SELECT * FROM task_history WHERE task_id = $1 ORDER BY created_at ASC`, taskID)
	return hs, err
}

// ========== HELPER ==========

func isUniqueViolation(err error) bool {
	return err != nil && (err.Error() == "pq: duplicate key value violates unique constraint" ||
		err.Error() == "UNIQUE constraint failed")
}
