package evaluation

import "testing"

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
		s.PassRate != 0.25 {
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
