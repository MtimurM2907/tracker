package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/tracker/internal/models"
	"github.com/tracker/internal/services"
)

type contextKey string

const userCtxKey contextKey = "user"

func WithUser(ctx context.Context, u *models.User) context.Context {
	return context.WithValue(ctx, userCtxKey, u)
}

func UserFromClaims(claims *services.Claims) *models.User {
	return &models.User{ID: claims.UserID, Email: claims.Email, Role: claims.Role}
}

// ========== HELPER FUNCTIONS ==========

func respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if data != nil {
		json.NewEncoder(w).Encode(data)
	}
}

func respondError(w http.ResponseWriter, status int, msg string) {
	respondJSON(w, status, map[string]string{"error": msg})
}

func requireWriteAccess(w http.ResponseWriter, user *models.User) bool {
	// RBAC:
	// - viewer: only read operations
	// - member/admin: can create/update/delete
	if user == nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return false
	}

	role := strings.ToLower(strings.TrimSpace(user.Role))
	switch role {
	case "admin", "member":
		return true
	case "viewer", "":
		respondError(w, http.StatusForbidden, "forbidden")
		return false
	default:
		respondError(w, http.StatusForbidden, "forbidden")
		return false
	}
}

func getUser(ctx context.Context) *models.User {
	u, _ := ctx.Value(userCtxKey).(*models.User)
	return u
}

func userResp(u *models.User) models.UserResponse {
	return models.UserResponse{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, CreatedAt: u.CreatedAt}
}

func projectResp(p *models.Project) models.ProjectResponse {
	return models.ProjectResponse{ID: p.ID, Name: p.Name, Description: p.Description,
		OwnerID: p.OwnerID, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func taskResp(t *models.Task) models.TaskResponse {
	return models.TaskResponse{ID: t.ID, ProjectID: t.ProjectID, Title: t.Title, Description: t.Description,
		Status: t.Status, Priority: t.Priority, AssigneeID: t.AssigneeID, DueDate: t.DueDate,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
}

func commentResp(c *models.Comment) models.CommentResponse {
	return models.CommentResponse{ID: c.ID, TaskID: c.TaskID, AuthorID: c.AuthorID,
		Content: c.Content, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

func historyResp(h *models.TaskHistory) models.TaskHistoryResponse {
	return models.TaskHistoryResponse{ID: h.ID, TaskID: h.TaskID, UserID: h.UserID,
		Action: h.Action, OldValue: h.OldValue, NewValue: h.NewValue, CreatedAt: h.CreatedAt}
}

// ========== AUTH HANDLER ==========

type AuthHandler struct {
	svc *services.AuthService
}

func NewAuthHandler(svc *services.AuthService) *AuthHandler {
	return &AuthHandler{svc: svc}
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	var req models.UserCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Email == "" || req.Password == "" || req.Name == "" {
		respondError(w, http.StatusBadRequest, "email, password and name are required")
		return
	}
	user, err := h.svc.Register(req)
	if err != nil {
		if err.Error() == "already exists" {
			respondError(w, http.StatusConflict, "user exists")
			return
		}
		respondError(w, http.StatusInternalServerError, "failed to create user")
		return
	}
	respondJSON(w, http.StatusCreated, userResp(user))
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var req models.UserLogin
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	tokens, err := h.svc.Login(req)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	respondJSON(w, http.StatusOK, tokens)
}

func (h *AuthHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.RefreshToken == "" {
		respondError(w, http.StatusBadRequest, "refresh_token is required")
		return
	}
	tokens, err := h.svc.Refresh(req.RefreshToken)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	respondJSON(w, http.StatusOK, tokens)
}

// ========== ME HANDLER ==========

type MeHandler struct {
	svc *services.AuthService
}

func NewMeHandler(svc *services.AuthService) *MeHandler {
	return &MeHandler{svc: svc}
}

func (h *MeHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if user == nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	respondJSON(w, http.StatusOK, userResp(user))
}

// ========== PROJECT HANDLER ==========

type ProjectHandler struct {
	svc *services.ProjectService
}

func NewProjectHandler(svc *services.ProjectService) *ProjectHandler {
	return &ProjectHandler{svc: svc}
}

func (h *ProjectHandler) Create(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	var req models.ProjectCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Name == "" {
		respondError(w, http.StatusBadRequest, "name is required")
		return
	}
	p, err := h.svc.Create(req, user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to create project")
		return
	}
	respondJSON(w, http.StatusCreated, projectResp(p))
}

func (h *ProjectHandler) GetAll(w http.ResponseWriter, r *http.Request) {
	ps, err := h.svc.GetAll()
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to get projects")
		return
	}
	resp := make([]models.ProjectResponse, len(ps))
	for i, p := range ps {
		resp[i] = projectResp(&p)
	}
	respondJSON(w, http.StatusOK, resp)
}

func (h *ProjectHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	p, err := h.svc.Get(id)
	if err != nil {
		if err == services.ErrProjectNotFound {
			respondError(w, http.StatusNotFound, "project not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "failed to get project")
		return
	}
	respondJSON(w, http.StatusOK, projectResp(p))
}

func (h *ProjectHandler) Update(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	id := mux.Vars(r)["id"]
	var req models.ProjectCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	p, err := h.svc.Update(id, req)
	if err != nil {
		if err == services.ErrProjectNotFound {
			respondError(w, http.StatusNotFound, "project not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "failed to update project")
		return
	}
	respondJSON(w, http.StatusOK, projectResp(p))
}

func (h *ProjectHandler) Delete(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	id := mux.Vars(r)["id"]
	if err := h.svc.Delete(id); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to delete project")
		return
	}
	respondJSON(w, http.StatusNoContent, nil)
}

// ========== TASK HANDLER ==========

type TaskHandler struct {
	svc *services.TaskService
}

func NewTaskHandler(svc *services.TaskService) *TaskHandler {
	return &TaskHandler{svc: svc}
}

func (h *TaskHandler) Create(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	projectID := mux.Vars(r)["id"]
	var req models.TaskCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Title == "" {
		respondError(w, http.StatusBadRequest, "title is required")
		return
	}
	t, err := h.svc.Create(projectID, req, user.ID)
	if err != nil {
		h.handleTaskErr(w, err)
		return
	}
	respondJSON(w, http.StatusCreated, taskResp(t))
}

func (h *TaskHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	t, err := h.svc.Get(id)
	if err != nil {
		if err == services.ErrTaskNotFound {
			respondError(w, http.StatusNotFound, "task not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "failed to get task")
		return
	}
	respondJSON(w, http.StatusOK, taskResp(t))
}

func (h *TaskHandler) GetByProject(w http.ResponseWriter, r *http.Request) {
	projectID := mux.Vars(r)["id"]
	filter := &models.TaskFilter{}

	q := r.URL.Query()
	if s := q.Get("status"); s != "" {
		filter.Status = &s
	}
	if p := q.Get("priority"); p != "" {
		filter.Priority = &p
	}
	if a := q.Get("assignee_id"); a != "" {
		filter.AssigneeID = &a
	}
	if d := q.Get("due_date_before"); d != "" {
		if t, err := time.Parse(time.RFC3339, d); err == nil {
			filter.DueDateBefore = &t
		}
	}
	if d := q.Get("due_date_after"); d != "" {
		if t, err := time.Parse(time.RFC3339, d); err == nil {
			filter.DueDateAfter = &t
		}
	}
	if s := q.Get("search"); s != "" {
		filter.Search = s
	}
	if l := q.Get("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil {
			filter.Limit = v
		}
	}
	if o := q.Get("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil {
			filter.Offset = v
		}
	}

	ts, err := h.svc.GetByProject(projectID, filter)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to get tasks")
		return
	}
	resp := make([]models.TaskResponse, len(ts))
	for i, t := range ts {
		resp[i] = taskResp(&t)
	}
	respondJSON(w, http.StatusOK, resp)
}

func (h *TaskHandler) Update(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	id := mux.Vars(r)["id"]
	var req models.TaskUpdate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	t, err := h.svc.Update(id, req, user.ID)
	if err != nil {
		h.handleTaskErr(w, err)
		return
	}
	respondJSON(w, http.StatusOK, taskResp(t))
}

func (h *TaskHandler) Delete(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	id := mux.Vars(r)["id"]
	if err := h.svc.Delete(id); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to delete task")
		return
	}
	respondJSON(w, http.StatusNoContent, nil)
}

func (h *TaskHandler) ChangeStatus(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	id := mux.Vars(r)["id"]
	var req models.TaskStatusChange
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	t, err := h.svc.ChangeStatus(id, req.Status, user.ID)
	if err != nil {
		h.handleTaskErr(w, err)
		return
	}
	respondJSON(w, http.StatusOK, taskResp(t))
}

func (h *TaskHandler) GetHistory(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	hs, err := h.svc.GetHistory(id)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to get history")
		return
	}
	resp := make([]models.TaskHistoryResponse, len(hs))
	for i, h := range hs {
		resp[i] = historyResp(&h)
	}
	respondJSON(w, http.StatusOK, resp)
}

func (h *TaskHandler) handleTaskErr(w http.ResponseWriter, err error) {
	switch err {
	case services.ErrTaskNotFound, services.ErrProjectNotFound:
		respondError(w, http.StatusNotFound, err.Error())
	case services.ErrUserNotFound, services.ErrDueDateInPast:
		respondError(w, http.StatusBadRequest, err.Error())
	case services.ErrInvalidStatusTransition:
		respondError(w, http.StatusBadRequest, err.Error())
	default:
		respondError(w, http.StatusInternalServerError, "failed to process task")
	}
}

// ========== COMMENT HANDLER ==========

type CommentHandler struct {
	svc *services.CommentService
}

func NewCommentHandler(svc *services.CommentService) *CommentHandler {
	return &CommentHandler{svc: svc}
}

func (h *CommentHandler) Create(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if !requireWriteAccess(w, user) {
		return
	}
	taskID := mux.Vars(r)["id"]
	var req models.CommentCreate
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if req.Content == "" {
		respondError(w, http.StatusBadRequest, "content is required")
		return
	}
	c, err := h.svc.Create(taskID, req, user.ID)
	if err != nil {
		if err == services.ErrTaskNotFound {
			respondError(w, http.StatusNotFound, "task not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "failed to create comment")
		return
	}
	respondJSON(w, http.StatusCreated, commentResp(c))
}

func (h *CommentHandler) GetByTask(w http.ResponseWriter, r *http.Request) {
	taskID := mux.Vars(r)["id"]
	cs, err := h.svc.GetByTaskID(taskID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to get comments")
		return
	}
	resp := make([]models.CommentResponse, len(cs))
	for i, c := range cs {
		resp[i] = commentResp(&c)
	}
	respondJSON(w, http.StatusOK, resp)
}

func (h *CommentHandler) Delete(w http.ResponseWriter, r *http.Request) {
	user := getUser(r.Context())
	if user == nil {
		respondError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !requireWriteAccess(w, user) {
		return
	}
	id := mux.Vars(r)["id"]
	isAdmin := user.Role == "admin"
	if err := h.svc.Delete(id, user.ID, isAdmin); err != nil {
		switch err {
		case services.ErrCommentNotFound:
			respondError(w, http.StatusNotFound, "comment not found")
		case services.ErrCommentDeleteDenied:
			respondError(w, http.StatusForbidden, "only author or admin can delete")
		default:
			respondError(w, http.StatusInternalServerError, "failed to delete comment")
		}
		return
	}
	respondJSON(w, http.StatusNoContent, nil)
}
