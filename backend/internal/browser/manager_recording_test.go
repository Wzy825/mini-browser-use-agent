package browser

import (
	"context"
	"testing"
	"time"
)

func TestManagerRecordingFinalization(t *testing.T) {
	for _, tc := range []struct {
		name string
		want int
	}{
		{"manual", 1}, {"shutdown", 1}, {"idle", 1}, {"max_lifetime", 1}, {"run_finished", 1},
		{"no_recording", 0}, {"unbound", 0}, {"shared_then_rebound", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := NewManager(time.Minute)
			start := time.Now().Add(-2 * time.Minute)
			rec := SessionRecording{File: "recording.gif", StartedAt: start}
			s := &Session{ID: "sid", Created: start, lastTouch: start, state: SessionRunning, recResult: &rec}
			m.sessions[s.ID] = s
			if tc.name != "unbound" {
				s.BindRun("first")
				s.BindRun("first")
			}
			n := 0
			m.SetRecordingSink(func(runID, sid string, got SessionRecording) {
				n++
				if runID != "first" || sid != s.ID || got != rec || s.State() != SessionStopped {
					t.Fatalf("录像归属或归档时机错误: %q %q %+v %q", runID, sid, got, s.State())
				}
			})
			switch tc.name {
			case "manual":
				if err := m.Stop(s.ID, "客户端请求"); err != nil {
					t.Fatal(err)
				}
			case "shutdown":
				m.Close()
			case "max_lifetime":
				s.lastTouch = time.Now()
				s.maxLifetime = time.Minute
			case "run_finished":
				s.lastTouch = time.Now()
				m.SetRunLookup(func(context.Context, string) (string, string, bool) {
					return "succeeded", "", true
				})
			case "no_recording":
				s.recResult = nil
			case "shared_then_rebound":
				s.BindRun("other")
				s.BindRun("first")
			}
			m.sweep()
			if s.State() != SessionStopped {
				t.Fatalf("会话未被回收: %s", s.State())
			}
			m.Close()
			if n != tc.want {
				t.Fatalf("登记次数 = %d, 期望 %d", n, tc.want)
			}
		})
	}
}
