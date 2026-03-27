package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/gorilla/mux"
	"github.com/jmoiron/sqlx"
	_ "github.com/lib/pq"

	"github.com/tracker/internal/config"
	"github.com/tracker/internal/handlers"
	"github.com/tracker/internal/middleware"
	"github.com/tracker/internal/repository"
	"github.com/tracker/internal/services"
)

func main() {
	cfg := config.Load()

	db, err := sqlx.Connect("postgres", cfg.DSN())
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("failed to ping database: %v", err)
	}

	log.Println("connected to database")

	// Инициализация репозиториев
	repos := repository.Init(db)

	// Инициализация сервисов
	authSvc := services.NewAuthService(repos.User, cfg)
	projectSvc := services.NewProjectService(repos.Project)
	taskSvc := services.NewTaskService(repos.Task, repos.Project, repos.User, repos.History)
	commentSvc := services.NewCommentService(repos.Comment, repos.Task)

	// Инициализация хендлеров
	authH := handlers.NewAuthHandler(authSvc)
	meH := handlers.NewMeHandler(authSvc)
	projectH := handlers.NewProjectHandler(projectSvc)
	taskH := handlers.NewTaskHandler(taskSvc)
	commentH := handlers.NewCommentHandler(commentSvc)

	// Middleware
	authMW := middleware.NewAuthMiddleware(authSvc)

	// Роутер
	r := mux.NewRouter()
	r.Use(middleware.LoggingMiddleware)

	// Public routes
	r.HandleFunc("/auth/register", authH.Register).Methods("POST")
	r.HandleFunc("/auth/login", authH.Login).Methods("POST")
	r.HandleFunc("/auth/refresh", authH.Refresh).Methods("POST")

	// Protected routes
	api := r.PathPrefix("").Subrouter()
	api.Use(authMW.Authenticate)

	api.HandleFunc("/me", meH.GetMe).Methods("GET")

	// Projects
	api.HandleFunc("/projects", projectH.Create).Methods("POST")
	api.HandleFunc("/projects", projectH.GetAll).Methods("GET")
	api.HandleFunc("/projects/{id}", projectH.Get).Methods("GET")
	api.HandleFunc("/projects/{id}", projectH.Update).Methods("PUT")
	api.HandleFunc("/projects/{id}", projectH.Delete).Methods("DELETE")

	// Tasks
	api.HandleFunc("/projects/{id}/tasks", taskH.Create).Methods("POST")
	api.HandleFunc("/projects/{id}/tasks", taskH.GetByProject).Methods("GET")
	api.HandleFunc("/tasks/{id}", taskH.Get).Methods("GET")
	api.HandleFunc("/tasks/{id}", taskH.Update).Methods("PUT")
	api.HandleFunc("/tasks/{id}", taskH.Delete).Methods("DELETE")
	api.HandleFunc("/tasks/{id}/status", taskH.ChangeStatus).Methods("POST")
	api.HandleFunc("/tasks/{id}/history", taskH.GetHistory).Methods("GET")

	// Comments
	api.HandleFunc("/tasks/{id}/comments", commentH.Create).Methods("POST")
	api.HandleFunc("/tasks/{id}/comments", commentH.GetByTask).Methods("GET")
	api.HandleFunc("/comments/{id}", commentH.Delete).Methods("DELETE")

	// Graceful shutdown
	go func() {
		sigChan := make(chan os.Signal, 1)
		signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
		<-sigChan
		log.Println("shutting down...")
		os.Exit(0)
	}()

	// Start server
	addr := ":" + cfg.ServerPort
	log.Printf("server starting on port %s", addr)
	if err := http.ListenAndServe(addr, r); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}
