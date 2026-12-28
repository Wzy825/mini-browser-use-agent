package server

import (
	"bytes"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

// 走真实浏览器和 SQLite，确认停会话后文件、回放和运行归属仍然一致。
func TestSessionRecordingArchive(t *testing.T) {
	useChromeTestDirs(t)
	t.Setenv("MBA_FFMPEG", filepath.Join(t.TempDir(), "missing-ffmpeg")) // 固定使用内置 GIF 编码器
	page := httptest.NewServer(http.FileServer(http.Dir("testdata/evaluation/site")))
	defer page.Close()
	for _, mode := range []string{"immediate", "manual", "idle", "shared"} {
		t.Run(mode, func(t *testing.T) {
			db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "recording.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			repo := runs.NewSQLiteRunRepository(db)
			mgr := browser.NewManager(time.Second)
			defer mgr.Close()
			h := NewRouter(Deps{Runs: runs.NewRunHandler(runs.NewRunService(repo)), History: repo, Sessions: mgr})
			create := func() string {
				var run runs.CreateRunResponse
				postHistory(t, h, "/runs", runs.CreateRunRequest{StartURL: page.URL, Goal: "读取标题"}, 202, &run)
				return run.RunID
			}
			id, other := create(), create()
			var created browser.CreateSessionResp
			postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{
				ProjectID: "test", ClientRequestID: id, RunID: id, TimeoutMinutes: 1, StartURL: page.URL,
				Viewport: browser.Viewport{W: 480, H: 320},
			}, 202, &created)
			sid := created.SessionID
			s, err := mgr.Get(sid)
			if err != nil {
				t.Fatal(err)
			}
			path := "/api/v1/sessions/" + sid
			postHistory(t, h, path+"/observe", browser.ObserveReq{RunID: id, StepNo: 1}, 200, nil)
			if mode == "shared" {
				postHistory(t, h, path+"/observe", browser.ObserveReq{RunID: other, StepNo: 1}, 200, nil)
			}
			if mode == "idle" {
				mgr.Start(t.Context())
				deadline := time.Now().Add(25 * time.Second)
				for s.State() != browser.SessionStopped && time.Now().Before(deadline) {
					time.Sleep(50 * time.Millisecond)
				}
				if s.Reason() != "空闲超时" {
					t.Fatalf("未按空闲策略回收会话: %q", s.Reason())
				}
				mgr.Close() // 等待本轮回收完成
			} else {
				if mode != "immediate" {
					time.Sleep(750 * time.Millisecond) // 另测跨过多个采样周期的录像
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(http.MethodPatch, path, nil))
				if w.Code != 200 {
					t.Fatalf("停止会话: %d %s", w.Code, w.Body)
				}
			}
			rec, ok := s.Recording()
			if !ok || rec.Size <= 0 || rec.Format != "gif" {
				t.Fatalf("会话未生成 GIF: %+v", rec)
			}
			for _, run := range []string{id, other} {
				prefix := "/api/runs/" + run
				replay := prefix + "/replay?step_no=1"
				ref := prefix + "/artifacts/recordings/" + sid + "/" + rec.File
				if run == other || mode == "shared" {
					w := httptest.NewRecorder()
					h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ref, nil))
					if w.Code != 404 {
						t.Fatalf("不应返回其他运行或共享会话的录像: %s GET %d", ref, w.Code)
					}
					var problem struct{ Code string }
					getJSON(t, h, replay, 404, &problem)
					if problem.Code != "REPLAY_NOT_FOUND" {
						t.Fatal(problem)
					}
					continue
				}
				var position evaluation.ReplayPosition
				getJSON(t, h, replay, 200, &position)
				var timeline struct{ Steps []evaluation.StepEvent }
				getJSON(t, h, prefix+"/timeline", 200, &timeline)
				if len(timeline.Steps) != 1 || position.RecordingRef != ref ||
					position.OffsetMS != timeline.Steps[0].OccurredAt.Sub(rec.StartedAt).Milliseconds() {
					t.Fatalf("录像步号定位与时间线不一致: %+v %+v", position, timeline)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, position.RecordingRef, nil))
				if w.Code != 200 || int64(w.Body.Len()) != rec.Size || w.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatalf("读取已归档的录像: %d, %d bytes, %v", w.Code, w.Body.Len(), w.Header())
				}
				g, err := gif.DecodeAll(bytes.NewReader(w.Body.Bytes()))
				if err != nil {
					t.Fatalf("读取完整动图失败: %v", err)
				}
				if len(g.Image) == 0 || (mode != "immediate" && len(g.Image) < 2) {
					t.Fatalf("录制帧数不足: %d", len(g.Image))
				}
				var durationMS int64
				for _, delay := range g.Delay {
					durationMS += int64(delay) * 10
				}
				if position.OffsetMS < 0 || position.OffsetMS >= durationMS {
					t.Fatalf("步骤偏移 %dms 超出可播放时长 %dms", position.OffsetMS, durationMS)
				}
			}
		})
	}
}
