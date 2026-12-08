package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"minibrowser/backend/internal/runs"
	"minibrowser/backend/internal/server"

)

func main() {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "./data/agent.db"
	}

	//打开数据库
	db, err := runs.OpenSQLite(dbPath)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("database close failed: %v", err)
		}
	}()

	//创建 Repository
	repo := runs.NewSQLiteRunRepository(db)

	//创建 Service
	runService := runs.NewRunService(repo)

	//创建 Handler
	runHandler := runs.NewRunHandler(runService)

	//创建 Router
	router := server.NewRouter(runHandler)

	//创建 HTTP Server
	api := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	serverErr := make(chan error, 1)

	go func ()  {
		log.Printf("Starting API on %s", addr)
    	serverErr <- api.ListenAndServe()
	}()

	select {
	case err := <-serverErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server error: %v",err)
		}
	case <-signalCtx.Done():
	log.Println("Received shutdown signal")

	shutdownCtx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	if err := api.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP server shutdown failed: %v", err)

		if closeErr := api.Close(); closeErr != nil {
			log.Printf("HTTP server force close failed: %v", closeErr)
		}
	} else {
		log.Println("HTTP server stopped gracefully")
	}
	}
}
