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

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/server"
)

func main() {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	// 监听 Ctrl+C：否则按 Ctrl+C 退出时 defer 不会执行，Chrome 子进程会残留
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	mgr := browser.NewManager(browser.SessionIdleTTL)
	mgr.Start(ctx)

	api := &http.Server{
		Addr:              addr,
		Handler:           server.NewRouter(server.Deps{Sessions: mgr}),
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = api.Shutdown(shutCtx)
	}()

	log.Printf("Starting API on %s", addr)
	if err := api.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("API 退出: %v", err)
	}

	// 显式收尾：不能只用 defer —— log.Fatal / os.Exit 会直接跳过 defer
	mgr.Close()
}
