package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"minibrowser/backend/internal/agent"
	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/runs"
	"minibrowser/backend/internal/server"
)

func main() {
	demo := flag.Bool("demo", false, "serve simulated evaluation runs")
	flag.Parse()

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	if *demo {
		api := &http.Server{
			Addr:              addr,
			Handler:           server.NewDemoRouter(),
			ReadHeaderTimeout: 5 * time.Second,
		}
		log.Printf("Starting demo API on %s", addr)
		if err := api.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
		return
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

	// 5. 创建 Run Service
	runService := runs.NewRunService(repo)

	// 6. 创建 Run Handler
	runHandler := runs.NewRunHandler(runService)

	// 7. 创建进程信号上下文
	signalCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	// 8. 初始化 Browser Session Manager
	mgr := browser.NewManager(browser.SessionIdleTTL)
	mgr.Start(signalCtx)
	mgr.SetRunLookup(func(ctx context.Context, runID string) (string, string, bool) {
		run, err := repo.GetByID(ctx, runID)
		if err != nil {
			return "", "", false
		}
		wait := ""
		if run.WaitReason != nil {
			wait = *run.WaitReason
		}
		return string(run.Status), wait, true
	})
	profileStore, err := browser.NewFileProfileStore(filepath.Dir(dbPath), mgr.ProfileInUse)
	if err != nil {
		log.Fatalf("init profile store: %v", err)
	}
	mgr.SetProfileMark(profileStore)
	// 9. 创建 Router，同时注入 Browser 和 Agent 依赖
	router := server.NewRouter(server.Deps{
		CaptureFailures: os.Getenv("MBA_CAPTURE_FAILURES") == "1",
		History:         repo,
		Sessions:        mgr,
		Runs:            runHandler,
		Profiles:        profileStore,
		RenameProfile: func(projectID, profileID, name string) (browser.RenameProfileResp, error) {
			return browser.RenameProfile(profileStore, projectID, profileID,
				browser.RenameProfileReq{Name: name}, time.Now())
		},
		DeleteProfile: func(projectID, profileID string) (browser.DeleteProfileResp, error) {
			return browser.DeleteProfile(profileStore, projectID, profileID, time.Now())
		},
		Tabs: func(sessionID string) (browser.TabsResp, error) {
			s, err := mgr.Get(sessionID)
			if err != nil {
				return browser.TabsResp{}, err
			}
			return s.Tabs(), nil
		},
	})

	// 10. 创建 HTTP Server
	api := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	var wg sync.WaitGroup

	// 11. 启动 OutboxPublisher
	outboxErr := make(chan error, 1)

	wg.Add(1)
	go func() {
		defer wg.Done()
		outboxErr <- outboxPublisher.Run(signalCtx)
	}()

	// 12. 启动 RabbitMQ 结果消费者
	consumerErr := make(chan error, 1)

	wg.Add(1)
	go func() {
		defer wg.Done()
		consumerErr <- rabbitMQClient.ConsumerResults(
			signalCtx,
			runService,
		)
	}()

	// 13. 启动 HTTP Server
	serverErr := make(chan error, 1)

	go func() {
		log.Printf("Starting API on %s", addr)
		serverErr <- api.ListenAndServe()
	}()

	// 14. 等待退出信号或服务异常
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

	// 15. 优雅关闭 HTTP Server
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

	// 16. 等待后台任务退出
	wg.Wait()

	// 17. 关闭 Browser Manager，避免 Chrome 子进程残留
	mgr.Close()

	log.Println("Go service stopped")
}
