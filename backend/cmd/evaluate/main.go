// Command evaluate 依次提交受控标题用例，输出带运行编号的 JSON 汇总。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

func main() {
	api := flag.String("api", "http://127.0.0.1:8080", "Go API 地址")
	timeout := flag.Duration("timeout", 2*time.Minute, "单条任务等待上限")
	flag.Parse()
	if flag.NArg() != 1 || *timeout <= 0 {
		fmt.Fprintln(os.Stderr, "usage: evaluate [-api URL] [-timeout 2m] cases.json")
		os.Exit(2)
	}
	data, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	var cases []runs.CreateRunRequest
	if err := json.Unmarshal(data, &cases); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	report, batchErr := batch(context.Background(), strings.TrimRight(*api, "/"), cases, *timeout, time.Second)
	outputErr := writeReport(os.Stdout, report, len(cases))
	if err := errors.Join(batchErr, outputErr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if report.Passed != len(cases) {
		os.Exit(1)
	}
}

func writeReport(w io.Writer, report evaluation.Summary, total int) error {
	if len(report.Results) == 0 {
		return nil
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if len(report.Results) == total {
		return enc.Encode(report)
	}
	return enc.Encode(struct {
		evaluation.Summary
		Partial bool
		Total   int
	}{Summary: report, Partial: true, Total: total})
}

func batch(ctx context.Context, base string, cases []runs.CreateRunRequest, timeout, poll time.Duration) (evaluation.Summary, error) {
	var report evaluation.Summary
	if len(cases) == 0 {
		return report, fmt.Errorf("用例为空")
	}
	for i, c := range cases {
		u, err := url.ParseRequestURI(c.StartURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.TrimSpace(c.ExpectedTitle) == "" || strings.TrimSpace(c.Goal) == "" {
			return report, fmt.Errorf("用例 %d 缺少 goal、有效 startUrl 或 expectedTitle", i+1)
		}
	}
	for i, c := range cases {
		single, cancel := context.WithTimeout(ctx, timeout)
		v, err := execute(single, base, c, poll)
		cancel()
		if err != nil {
			return report, fmt.Errorf("用例 %d，运行 %q: %w", i+1, v.RunID, err)
		}
		report.Results = append(report.Results, v)
		if v.Passed {
			report.Passed++
		}
		// 中断时只按已获得判定的用例统计。
		report.PassRate = float64(report.Passed) / float64(len(report.Results))
	}
	return report, nil
}

func execute(ctx context.Context, base string, c runs.CreateRunRequest, poll time.Duration) (evaluation.Verdict, error) {
	var result evaluation.Verdict
	data, err := json.Marshal(c)
	if err != nil {
		return result, err
	}
	var created runs.CreateRunResponse
	if err := request(ctx, http.MethodPost, base+"/runs", bytes.NewReader(data), 202, &created); err != nil {
		return result, err
	}
	id := created.RunID
	if id == "" {
		return result, fmt.Errorf("创建任务未返回 runId")
	}
	result.RunID = id
	path := url.PathEscape(id)
	for {
		var detail runs.GetRunResponse
		if err := request(ctx, http.MethodGet, base+"/runs/"+path, nil, 200, &detail); err != nil {
			return result, err
		}
		if detail.RunID != id {
			return result, fmt.Errorf("详情运行编号不匹配")
		}
		switch detail.Status {
		case runs.RunStatusSucceeded, runs.RunStatusFailed:
			var verdict evaluation.Verdict
			if err := request(ctx, http.MethodGet, base+"/api/runs/"+path+"/evaluation", nil, 200, &verdict); err != nil {
				return result, err
			}
			if verdict.RunID != id || verdict.Status != string(detail.Status) || verdict.Expected != strings.TrimSpace(c.ExpectedTitle) {
				return result, fmt.Errorf("评测结果与用例或运行不符")
			}
			return verdict, nil
		case runs.RunStatusRunning, runs.RunStatusPending:
			select {
			case <-ctx.Done():
				return result, ctx.Err()
			case <-time.After(poll):
			}
		default:
			return result, fmt.Errorf("任务状态 %q 无法自动评测", detail.Status)
		}
	}
}

func request(ctx context.Context, method, endpoint string, body io.Reader, want int, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != want {
		return fmt.Errorf("%s %s HTTP %d", method, req.URL.Path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
