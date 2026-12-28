package browser

import "testing"

func TestDownloadOwnershipWithLateEvents(t *testing.T) {
	const url = "https://example.test/sales.csv"
	newSession := func() *Session {
		s := &Session{}
		s.BindRun("A")
		return s
	}
	event := func(s *Session, id string) {
		s.downloads.started(url, id, "sales.csv", s.sharedRuns)
	}
	t.Run("overlap_same_url", func(t *testing.T) {
		s := newSession()
		s.beginDownloads(url)
		s.endDownloads(false)
		s.BindRun("B")
		s.beginDownloads(url + "#second")
		event(s, "first")
		event(s, "second")
		if len(s.downloads.files) != 0 {
			t.Fatal("重叠请求的下载事件无法区分归属")
		}
		s.endDownloads(false)
		s.BindRun("C")
		s.beginDownloads(url)
		event(s, "third")
		if _, ok := s.downloads.files["third"]; !ok {
			t.Fatal("旧请求都已返回，后续独立下载应可归档")
		}
	})
	t.Run("two_pending_requests", func(t *testing.T) {
		s := newSession()
		for i := 0; i < 2; i++ {
			s.beginDownloads(url)
			s.endDownloads(false)
		}
		event(s, "first")
		s.BindRun("B")
		s.beginDownloads(url)
		event(s, "second")
		if len(s.downloads.files) != 0 {
			t.Fatal("第二个旧请求仍可能归到新运行")
		}
	})
	t.Run("script_then_direct_link", func(t *testing.T) {
		s := newSession()
		s.beginDownloads("")
		s.endDownloads(false)
		s.BindRun("B")
		s.beginDownloads(url)
		event(s, "script")
		if len(s.downloads.files) != 0 {
			t.Fatal("前一次运行的脚本下载没有可信目标，无法区分后续同地址下载")
		}
	})
	t.Run("unrelated_or_invalid_files", func(t *testing.T) {
		s := newSession()
		s.beginDownloads(url)
		s.downloads.started("https://example.test/other.csv", "other", "sales.csv", false)
		s.downloads.started(url, "../outside", "sales.csv", false)
		s.downloads.started(url, "guid", "../sales.csv", false)
		if len(s.downloads.files) != 0 {
			t.Fatal("不相关或非法的下载不能被归档")
		}
	})
}
