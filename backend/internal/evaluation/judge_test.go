package evaluation

import (
	"testing"
	"time"
)

func TestFailureEvidence(t *testing.T) {
	at := time.Unix(123, 0)
	run := RunSnapshot{
		TitleCase: TitleCase{RunID: "r", Status: "failed", Expected: "Sales"},
		Steps: []StepEvent{
			{RunID: "r", SessionID: "s", StepNo: 2, Action: "click", Status: "failed", OccurredAt: at},
			{RunID: "r", SessionID: "s", StepNo: 1, Action: "open", Status: "succeeded"},
		},
		Artifacts: []Artifact{
			{ID: "other", ArtifactInput: ArtifactInput{RunID: "other", SessionID: "s", StepNo: 2, Kind: ArtifactScreenshot}},
			{ID: "session", ArtifactInput: ArtifactInput{RunID: "r", SessionID: "other", StepNo: 2, Kind: ArtifactScreenshot}},
			{ID: "early", ArtifactInput: ArtifactInput{RunID: "r", SessionID: "s", StepNo: 1, Kind: ArtifactScreenshot}},
			{ID: "file", ArtifactInput: ArtifactInput{RunID: "r", SessionID: "s", StepNo: 2, Kind: ArtifactDownload}},
		},
		Recording: Recording{Ref: "/run.mp4", StartedAt: at},
	}
	v, err := run.JudgeTitle()
	if err != nil || v.Evidence == nil || v.Evidence.ScreenshotID != "" || v.Evidence.ErrorCode != "" ||
		v.Evidence.RecordingOffsetMS == nil || *v.Evidence.RecordingOffsetMS != 0 {
		t.Fatalf("录像起点或产物归属错误：%+v %v", v.Evidence, err)
	}

	// 录像时间异常时仍可展示截图，不能用本地路径替代公开引用。
	run.Recording.StartedAt = at.Add(time.Second)
	shot := ArtifactInput{RunID: "r", SessionID: "s", StepNo: 2, Kind: ArtifactScreenshot, Path: "private.png"}
	run.Artifacts = append(run.Artifacts, Artifact{ID: "first", ArtifactInput: shot}, Artifact{ID: "second", ArtifactInput: shot})
	v, err = run.JudgeTitle()
	if err != nil || v.Passed || v.FailedStep != 2 || v.Evidence == nil || v.Evidence.ScreenshotID != "first" ||
		v.Evidence.Screenshot != "" || v.Evidence.RecordingRef != "" || v.Evidence.RecordingOffsetMS != nil {
		t.Fatalf("录像异常时的失败证据：%+v %v", v.Evidence, err)
	}

	// 重试成功后发生任务级错误，不能归因于先前失败的步骤。
	run.Steps = append(run.Steps, StepEvent{RunID: "r", SessionID: "s", StepNo: 3, Status: "succeeded"})
	run.Failure = "worker stopped"
	v, err = run.JudgeTitle()
	if err != nil || v.FailedStep != 0 || v.Evidence != nil || v.Reason != run.Failure {
		t.Fatalf("任务级失败被错误关联：%+v %v", v, err)
	}
}

func TestEvaluateBatch(t *testing.T) {
	// 准备四条模拟任务。
	cases := []TitleCase{
		{
			RunID:    "ok",
			Status:   "succeeded",
			Expected: "销售概览",
			Actual:   "销售概览",
		},
		{
			RunID:    "load",
			Status:   "failed",
			Expected: "销售概览",
		},
		{
			RunID:    "click",
			Status:   "failed",
			Expected: "销售概览",
		},
		{
			RunID:    "wrong",
			Status:   "succeeded",
			Expected: "销售概览",
			Actual:   "报表首页",
		},
	}

	// 模拟 Agent 产生的执行步骤。
	events := []StepEvent{
		{
			RunID:  "click",
			StepNo: 2,
			Status: "failed",
			Error: &StepError{
				Code:    "ACTION_TIMEOUT",
				Message: "点击超时",
			},
		},
		{
			RunID:  "load",
			StepNo: 1,
			Status: "failed",
			Error: &StepError{
				Code:    "PAGE_TIMEOUT",
				Message: "页面未加载",
			},
		},
		{
			RunID:  "click",
			StepNo: 1,
			Status: "succeeded",
		},
	}

	// 执行批量评测。
	s, err := EvaluateBatch(cases, events)

	if err != nil {
		t.Fatal(err)
	}

	// 输出统计结果。
	t.Logf(
		"总数 %d，通过 %d，通过率 %.0f%%",
		len(s.Results),
		s.Passed,
		s.PassRate*100,
	)

	// 输出每条任务的评测详情。
	for _, v := range s.Results {
		t.Logf(
			"%s 通过=%t 失败步号=%d 原因=%s",
			v.RunID,
			v.Passed,
			v.FailedStep,
			v.Reason,
		)
	}

	// 检查汇总结果是否正确。
	if len(s.Results) != 4 ||
		s.Passed != 1 ||
		s.PassRate != 0.25 || s.Timed != 0 || s.AverageMS != nil ||
		len(s.Categories) != 3 || s.Categories["操作超时"] != 1 ||
		s.Categories["页面加载超时"] != 1 || s.Categories["标题不符"] != 1 {
		t.Fatalf("汇总错误: %+v", s)
	}

	// 检查各条任务的判定是否正确。
	r := s.Results

	if !r[0].Passed ||
		r[1].FailedStep != 1 ||
		r[2].FailedStep != 2 ||
		r[2].Reason != "ACTION_TIMEOUT 点击超时" ||
		r[3].Passed ||
		r[3].FailedStep != 0 ||
		r[3].Reason == "" {
		t.Fatalf("判定错误: %+v", r)
	}
}

func TestSummaryMissingDurationAndEvidence(t *testing.T) {
	ms := int64(27)
	s := SummarizeVerdicts([]Verdict{
		{TitleCase: TitleCase{Status: "failed"}},
		{TitleCase: TitleCase{Status: "succeeded", DurationMS: &ms}, Passed: true},
	})
	if s.Timed != 1 || s.AverageMS == nil || *s.AverageMS != 27 || s.Categories["其他执行失败"] != 1 || s.PassRate != 0.5 {
		t.Fatal(s)
	}
}
