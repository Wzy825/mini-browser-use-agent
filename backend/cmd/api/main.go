package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"minibrowser/backend/internal/server"
)

func main() {
	demo := flag.Bool("demo", false, "serve simulated evaluation runs")
	flag.Parse()

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	makeRouter := server.NewRouter
	if *demo {
		makeRouter = server.NewDemoRouter
		log.Print("Demo mode: serving simulated runs only")
	}
	api := &http.Server{
		Addr:              addr,
		Handler:           makeRouter(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("Starting API on %s", addr)
	log.Fatal(api.ListenAndServe())
}
