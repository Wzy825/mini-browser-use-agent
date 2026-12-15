package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"minibrowser/backend/internal/agent"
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

	rabbitMQURL := os.Getenv("RABBITMQ_URL")
	if rabbitMQURL == "" {
		rabbitMQURL = "amqp://agent:123456@127.0.0.1:5672/"
	}

	// 1. 打开数据库
	db, err := runs.OpenSQLite(dbPath)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("database close failed: %v", err)
		}
	}()

	// 2. 初始化 RabbitMQ
	rabbitMQClient, err := agent.NewRabbitMQClient(rabbitMQURL)
	if err != nil {
		log.Fatalf("failed to connect RabbitMQ: %v", err)
	}
	defer rabbitMQClient.Close()

	// 3. 创建 Repository
	repo := runs.NewSQLiteRunRepository(db)

	// 4. 创建 OutboxPublisher
	outboxPublisher := runs.NewOutboxPublisher(
		repo,
		rabbitMQClient,
		10,
		time.Second,
	)

	// 4. 创建 Service，注入 RabbitMQ 发布器
	runService := runs.NewRunService(repo)

	// 5. 创建 Handler
	runHandler := runs.NewRunHandler(runService)

	// 6. 创建 Router
	router := server.NewRouter(runHandler)

	// 7. 创建 HTTP Server
	api := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	// 8. 创建进程信号上下文
	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	var wg sync.WaitGroup

	// 9. 启动 OutboxPublisher
	outboxErr := make(chan error, 1)

	wg.Add(1)
	go func() {
		defer wg.Done()
		outboxErr <- outboxPublisher.Run(signalCtx)
	}()

	// 9. 启动 RabbitMQ 结果消费者
	consumerErr := make(chan error, 1)

	wg.Add(1)
	go func() {
		defer wg.Done()
		consumerErr <- rabbitMQClient.ConsumerResults(
			signalCtx,
			runService,
		)
	}()

	// 10. 启动 HTTP Server
	serverErr := make(chan error, 1)

	go func() {
		log.Printf("Starting API on %s", addr)
		serverErr <- api.ListenAndServe()
	}()

	// 11. 等待退出信号或服务异常
	select {
	case err := <-serverErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("HTTP server error: %v", err)
		}

	case err := <-consumerErr:
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Printf("RabbitMQ consumer error: %v", err)
		}

	case err := <-outboxErr:
    if err != nil && !errors.Is(err, context.Canceled) {
        log.Printf("Outbox publisher error: %v", err)
    }

	case <-signalCtx.Done():
		log.Println("Received shutdown signal")
	}

	stop()

	// 12. 优雅关闭 HTTP Server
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

	wg.Wait()

	log.Println("Go service stopped")
}
