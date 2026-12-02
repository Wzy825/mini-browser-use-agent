package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"minibrowser/backend/internal/server"
)

func main() {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	api := &http.Server{
		Addr:              addr,
		Handler:           server.NewRouter(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("Starting API on %s", addr)
	log.Fatal(api.ListenAndServe())
}
