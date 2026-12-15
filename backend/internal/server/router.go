package server

import (
	"io"
	"net/http"
)

func NewRouter() *http.ServeMux {
	return newRouter(runQueries{})
}

func newRouter(q runQueries) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("GET /api/runs/{runId}/timeline", q.withRun(q.timeline))
	mux.HandleFunc("GET /api/runs/{runId}/artifacts", q.withRun(q.listArtifacts))
	mux.HandleFunc("GET /api/runs/{runId}/replay", q.withRun(q.replay))
	mux.HandleFunc("GET /api/runs/{runId}/evaluation", q.withRun(q.evaluate))
	return mux
}
