package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"minibrowser/backend/internal/runs"
)

func TestBatch(t *testing.T) {
	var posts atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/runs":
			if r.Method != "POST" {
				t.Error("expected POST")
			}
			w.WriteHeader(202)
			fmt.Fprintf(w, `{"runId":"r%d","status":"pending"}`, posts.Add(1))
		case "/runs/r1":
			fmt.Fprint(w, `{"runId":"r1","status":"succeeded"}`)
		case "/runs/r2":
			fmt.Fprint(w, `{"runId":"r2","status":"failed"}`)
		case "/runs/r3":
			fmt.Fprint(w, `{"runId":"r3","status":"running"}`)
		case "/api/runs/r1/evaluation":
			fmt.Fprint(w, `{"run_id":"r1","status":"succeeded","expected":"A","actual":"A","passed":true}`)
		case "/api/runs/r2/evaluation":
			fmt.Fprint(w, `{"run_id":"r2","status":"failed","expected":"A","passed":false,"reason":"timeout","failed_step":2}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	c := runs.CreateRunRequest{Goal: "read title", StartURL: "https://example.org", ExpectedTitle: "A"}
	ctx := context.Background()
	if _, err := batch(ctx, api.URL, []runs.CreateRunRequest{c, {}}, time.Second, time.Millisecond); err == nil || posts.Load() != 0 {
		t.Fatal("invalid cases submitted")
	}
	report, err := batch(ctx, api.URL, []runs.CreateRunRequest{c, c}, 3*time.Second, time.Millisecond)
	if err != nil || report.Passed != 1 || report.PassRate != 0.5 || len(report.Results) != 2 || report.Results[1].FailedStep != 2 || report.Results[1].Reason != "timeout" {
		t.Fatal(report, err)
	}
	if _, err := batch(ctx, api.URL, []runs.CreateRunRequest{c}, 100*time.Millisecond, time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
