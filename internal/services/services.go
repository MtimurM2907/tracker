package services

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/tracker/internal/config"
	"github.com/tracker/internal/models"
	"github.com/tracker/internal/repository"
)

var (
	ErrInvalidCredentials      = errors.New("invalid credentials")
	ErrInvalidToken            = errors.New("invalid token")
	ErrInvalidStatusTransition = errors.New("invalid status transition")
	ErrDueDateInPast           = errors.New("due date cannot be in the past")
	ErrProjectNotFound         = errors.New("project not found")
	ErrTaskNotFound            = errors.New("task not found")
	ErrUserNotFound            = errors.New("user not found")
	ErrCommentNotFound         = errors.New("comment not found")
	ErrCommentDeleteDenied     = errors.New("only author or admin can delete")
)

// ========== AUTH SERVICE ==========

type AuthService struct {
	userRepo repository.UserRepository
	config   *config.Config
}

func NewAuthService(userRepo repository.UserRepository, cfg *config.Config) *AuthService {
	return &AuthService{userRepo: userRepo, config: cfg}
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

type Claims struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

func (s *AuthService) Register(input models.UserCreate) (*models.User, error) {
	hash, _ := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	user := &models.User{
		ID:           uuid.New().String(),
		Email:        input.Email,
		PasswordHash: string(hash),
		Name:         input.Name,
		Role:         "viewer",
	}
	if err := s.userRepo.Create(user); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *AuthService) Login(input models.UserLogin) (*TokenPair, error) {
	user, err := s.userRepo.GetByEmail(input.Email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(input.Password)) != nil {
		return nil, ErrInvalidCredentials
	}
	return s.generateTokens(user)
}

func (s *AuthService) generateTokens(user *models.User) (*TokenPair, error) {
	accessClaims := &Claims{UserID: user.ID, Email: user.Email, Role: user.Role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.config.JWTAccessExpiry))}}
	refreshClaims := &Claims{UserID: user.ID, Email: user.Email, Role: user.Role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(s.config.JWTRefreshExpiry))}}

	accessToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims).SignedString([]byte(s.config.JWTSecret))
	refreshToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, refreshClaims).SignedString([]byte(s.config.JWTSecret))

	return &TokenPair{AccessToken: accessToken, RefreshToken: refreshToken}, nil
}

func (s *AuthService) ValidateToken(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		return []byte(s.config.JWTSecret), nil
	})
	if err != nil {
		return nil, ErrInvalidToken
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

func (s *AuthService) Refresh(refreshToken string) (*TokenPair, error) {
	claims, err := s.ValidateToken(refreshToken)
	if err != nil {
		return nil, ErrInvalidToken
	}
	user, err := s.userRepo.GetByID(claims.UserID)
	if err != nil {
		return nil, ErrInvalidToken
	}
	return s.generateTokens(user)
}

func (s *AuthService) GetUser(id string) (*models.User, error) {
	return s.userRepo.GetByID(id)
}

// ========== PROJECT SERVICE ==========

type ProjectService struct {
	projectRepo repository.ProjectRepository
}

func NewProjectService(projectRepo repository.ProjectRepository) *ProjectService {
	return &ProjectService{projectRepo: projectRepo}
}

func (s *ProjectService) Create(input models.ProjectCreate, ownerID string) (*models.Project, error) {
	p := &models.Project{ID: uuid.New().String(), Name: input.Name, Description: input.Description, OwnerID: ownerID}
	if err := s.projectRepo.Create(p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *ProjectService) Get(id string) (*models.Project, error) {
	p, err := s.projectRepo.GetByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrProjectNotFound
		}
		return nil, err
	}
	return p, nil
}

func (s *ProjectService) GetAll() ([]models.Project, error) {
	return s.projectRepo.GetAll()
}

func (s *ProjectService) Update(id string, input models.ProjectCreate) (*models.Project, error) {
	p, err := s.projectRepo.GetByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrProjectNotFound
		}
		return nil, err
	}
	p.Name = input.Name
	p.Description = input.Description
	if err := s.projectRepo.Update(p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *ProjectService) Delete(id string) error {
	return s.projectRepo.Delete(id)
}

// ========== TASK SERVICE ==========

type TaskService struct {
	taskRepo    repository.TaskRepository
	projectRepo repository.ProjectRepository
	userRepo    repository.UserRepository
	historyRepo repository.TaskHistoryRepository
}

func NewTaskService(taskRepo repository.TaskRepository, projectRepo repository.ProjectRepository,
	userRepo repository.UserRepository, historyRepo repository.TaskHistoryRepository) *TaskService {
	return &TaskService{taskRepo: taskRepo, projectRepo: projectRepo, userRepo: userRepo, historyRepo: historyRepo}
}

func isValidStatusTransition(from, to string) bool {
	switch from {
	case "todo":
		return to == "in_progress"
	case "in_progress":
		return to == "todo" || to == "done"
	case "done":
		return to == "in_progress"
	}
	return false
}

func (s *TaskService) Create(projectID string, input models.TaskCreate, userID string) (*models.Task, error) {
	if _, err := s.projectRepo.GetByID(projectID); err != nil {
		return nil, ErrProjectNotFound
	}
	if input.DueDate != nil && input.DueDate.Before(time.Now()) {
		return nil, ErrDueDateInPast
	}
	if input.AssigneeID != nil {
		if _, err := s.userRepo.GetByID(*input.AssigneeID); err != nil {
			return nil, ErrUserNotFound
		}
	}
	if input.Status == "" {
		input.Status = "todo"
	}
	if input.Priority == "" {
		input.Priority = "medium"
	}

	t := &models.Task{ID: uuid.New().String(), ProjectID: projectID, Title: input.Title,
		Description: input.Description, Status: input.Status, Priority: input.Priority,
		AssigneeID: input.AssigneeID, DueDate: input.DueDate}

	if err := s.taskRepo.Create(t); err != nil {
		return nil, err
	}
	s.addHistory(t.ID, userID, "created", nil, nil)
	return t, nil
}

func (s *TaskService) Get(id string) (*models.Task, error) {
	t, err := s.taskRepo.GetByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrTaskNotFound
		}
		return nil, err
	}
	return t, nil
}

func (s *TaskService) GetByProject(projectID string, filter *models.TaskFilter) ([]models.Task, error) {
	return s.taskRepo.GetByProjectID(projectID, filter)
}

func (s *TaskService) Update(id string, input models.TaskUpdate, userID string) (*models.Task, error) {
	t, err := s.taskRepo.GetByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrTaskNotFound
		}
		return nil, err
	}

	var (
		oldAssignee *string
		newAssignee *string
	)

	if input.Title != nil {
		t.Title = *input.Title
	}
	if input.Description != nil {
		t.Description = *input.Description
	}
	if input.Priority != nil {
		t.Priority = *input.Priority
	}
	if input.AssigneeID != nil {
		oldAssignee = t.AssigneeID
		if *input.AssigneeID != nil {
			if _, err := s.userRepo.GetByID(**input.AssigneeID); err != nil {
				return nil, ErrUserNotFound
			}
		}
		t.AssigneeID = *input.AssigneeID
		newAssignee = t.AssigneeID
	}
	if input.DueDate != nil {
		if *input.DueDate != nil && (*input.DueDate).Before(time.Now()) {
			return nil, ErrDueDateInPast
		}
		t.DueDate = *input.DueDate
	}

	if err := s.taskRepo.Update(t); err != nil {
		return nil, err
	}

	if input.AssigneeID != nil {
		var oldVal, newVal *string
		if oldAssignee != nil {
			v := *oldAssignee
			oldVal = &v
		}
		if newAssignee != nil {
			v := *newAssignee
			newVal = &v
		}
		if (oldVal == nil) != (newVal == nil) || (oldVal != nil && newVal != nil && *oldVal != *newVal) {
			s.addHistory(t.ID, userID, "assignee_changed", oldVal, newVal)
		}
	}

	return t, nil
}

func (s *TaskService) Delete(id string) error {
	return s.taskRepo.Delete(id)
}

func (s *TaskService) ChangeStatus(id, newStatus, userID string) (*models.Task, error) {
	t, err := s.taskRepo.GetByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrTaskNotFound
		}
		return nil, err
	}

	if t.Status != newStatus && !isValidStatusTransition(t.Status, newStatus) {
		return nil, ErrInvalidStatusTransition
	}

	oldStatus := t.Status
	t.Status = newStatus
	if err := s.taskRepo.Update(t); err != nil {
		return nil, err
	}

	s.addHistory(t.ID, userID, "status_changed", &oldStatus, &newStatus)
	return t, nil
}

func (s *TaskService) GetHistory(taskID string) ([]models.TaskHistory, error) {
	return s.historyRepo.GetByTaskID(taskID)
}

func (s *TaskService) addHistory(taskID, userID, action string, oldValue, newValue *string) {
	h := &models.TaskHistory{ID: uuid.New().String(), TaskID: taskID, UserID: userID,
		Action: action, OldValue: oldValue, NewValue: newValue}
	_ = s.historyRepo.Create(h)
}

// ========== COMMENT SERVICE ==========

type CommentService struct {
	commentRepo repository.CommentRepository
	taskRepo    repository.TaskRepository
}

func NewCommentService(commentRepo repository.CommentRepository, taskRepo repository.TaskRepository) *CommentService {
	return &CommentService{commentRepo: commentRepo, taskRepo: taskRepo}
}

func (s *CommentService) Create(taskID string, input models.CommentCreate, authorID string) (*models.Comment, error) {
	if _, err := s.taskRepo.GetByID(taskID); err != nil {
		return nil, ErrTaskNotFound
	}
	c := &models.Comment{ID: uuid.New().String(), TaskID: taskID, AuthorID: authorID, Content: input.Content}
	if err := s.commentRepo.Create(c); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *CommentService) GetByTaskID(taskID string) ([]models.Comment, error) {
	return s.commentRepo.GetByTaskID(taskID)
}

func (s *CommentService) Delete(id, userID string, isAdmin bool) error {
	c, err := s.commentRepo.GetByID(id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrCommentNotFound
		}
		return err
	}
	if !isAdmin && c.AuthorID != userID {
		return ErrCommentDeleteDenied
	}
	return s.commentRepo.Delete(id)
}
