package server

import (
	"io"
	"net/http"

	"minibrowser/backend/internal/evaluation"
)

func NewRouter() *http.ServeMux {
	return NewRouterWithRuns(&evaluation.RunStore{})
}

// NewRouterWithRuns 让执行模块写入的运行记录立即可查。
func NewRouterWithRuns(store *evaluation.RunStore) *http.ServeMux {
	return newRouter(store)
}

func newRouter(source runSource) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("GET /api/runs/{runId}/timeline", withRun(source, timeline))
	mux.HandleFunc("GET /api/runs/{runId}/artifacts", withRun(source, listArtifacts))
	mux.HandleFunc("GET /api/runs/{runId}/replay", withRun(source, replay))
	mux.HandleFunc("GET /api/runs/{runId}/evaluation", withRun(source, evaluate))
	return mux
}
