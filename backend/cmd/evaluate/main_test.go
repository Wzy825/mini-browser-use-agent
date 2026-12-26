package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"minibrowser/backend/internal/evaluation"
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
			fmt.Fprint(w, `{"run_id":"r1","status":"succeeded","expected":"A","actual":"A","passed":true,"duration_ms":0}`)
		case "/api/runs/r2/evaluation":
			fmt.Fprint(w, `{"run_id":"r2","status":"failed","expected":"A","passed":false,"duration_ms":1501,"reason":"timeout","failed_step":2,
				"evidence":{"action":"click","error_code":"timeout","screenshot_id":"a2","screenshot":"/fail.png","recording_ref":"/run.mp4","recording_offset_ms":0}}`)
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
	checkEvidence := func(report evaluation.Summary) {
		t.Helper()
		e := report.Results[1].Evidence
		if e == nil || e.Action != "click" || e.ErrorCode != "timeout" || e.ScreenshotID != "a2" ||
			e.Screenshot != "/fail.png" || e.RecordingRef != "/run.mp4" || e.RecordingOffsetMS == nil || *e.RecordingOffsetMS != 0 {
			t.Fatalf("批量评测丢失失败证据：%+v", e)
		}
	}
	checkEvidence(report)
	checkStats := func(report evaluation.Summary, total int) {
		t.Helper()
		var buf bytes.Buffer
		if err := writeReport(&buf, report, total); err != nil {
			t.Fatal(err)
		}
		var stats struct {
			Timed      int
			AverageMS  *float64
			Categories map[string]int
			Results    []struct {
				DurationMS *int64 `json:"duration_ms"`
			}
		}
		if err := json.Unmarshal(buf.Bytes(), &stats); err != nil {
			t.Fatal(err)
		}
		if stats.Timed != 2 || stats.AverageMS == nil || *stats.AverageMS != 750.5 ||
			len(stats.Categories) != 1 || stats.Categories["点击超时"] != 1 ||
			len(stats.Results) != 2 || stats.Results[0].DurationMS == nil || *stats.Results[0].DurationMS != 0 ||
			stats.Results[1].DurationMS == nil || *stats.Results[1].DurationMS != 1501 {
			t.Fatalf("批量报告丢失耗时或分类: %s", buf.String())
		}
	}
	checkStats(report, 2)
	if _, err := batch(ctx, api.URL, []runs.CreateRunRequest{c}, 100*time.Millisecond, time.Second); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}

	// 重新从 r1 开始，第三条超时后不应提交第四条。
	posts.Store(0)
	report, err = batch(ctx, api.URL, []runs.CreateRunRequest{c, c, c, c}, time.Second, 2*time.Second)
	if !errors.Is(err, context.DeadlineExceeded) || posts.Load() != 3 {
		t.Fatalf("提交 %d 条，期望第 3 条超时后停止：%v", posts.Load(), err)
	}
	if len(report.Results) != 2 || report.Results[0].RunID != "r1" || report.Results[1].RunID != "r2" ||
		report.Passed != 1 || report.PassRate != 0.5 {
		t.Fatalf("中断时应保留前两条判定及通过率：%+v", report)
	}
	var buf bytes.Buffer
	if err := writeReport(&buf, report, 4); err != nil {
		t.Fatal(err)
	}
	var out struct {
		evaluation.Summary
		Partial bool
		Total   int
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Partial || out.Total != 4 || len(out.Results) != 2 || out.Passed != 1 ||
		out.PassRate != 0.5 || out.Results[1].FailedStep != 2 || out.Results[1].Reason != "timeout" {
		t.Fatal(buf.String())
	}
	checkEvidence(out.Summary)
	checkStats(report, 4)
}

func TestWriteReport(t *testing.T) {
	var buf bytes.Buffer
	if err := writeReport(&buf, evaluation.Summary{}, 1); err != nil || buf.Len() != 0 {
		t.Fatalf("无判定时不应输出报告：%q，错误：%v", buf.String(), err)
	}

	report := evaluation.Summary{Results: []evaluation.Verdict{{Passed: true}}, Passed: 1, PassRate: 1}
	if err := writeReport(&buf, report, 1); err != nil {
		t.Fatal(err)
	}
	want, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(buf.Bytes()), want) {
		t.Fatalf("完整报告格式发生变化：%s", buf.String())
	}
}
