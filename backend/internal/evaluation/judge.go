package evaluation

import (
	"errors"
	"fmt"
	"log"
	"strings"
)

// TitleCase 表示一条等待评测的标题读取任务。
type TitleCase struct {
	RunID      string  `json:"run_id"`
	Status     string  `json:"status"`
	WaitReason *string `json:"-"`
	Expected   string  `json:"expected"`
	Actual     string  `json:"actual"`
}

// Verdict 表示一条任务的评测结论。
type Verdict struct {
	TitleCase
	Passed bool `json:"passed"`
	FailureDetail
}

// FailureDetail 也适用于未设置预期标题的执行失败，不代表评测结论。
type FailureDetail struct {
	FailedStep int              `json:"failed_step,omitempty"`
	Reason     string           `json:"reason,omitempty"`
	Evidence   *FailureEvidence `json:"evidence,omitempty"`
}

// FailureEvidence 只关联失败步骤。偏移为零表示录像起点，nil 表示无法定位。
type FailureEvidence struct {
	Action            string `json:"action,omitempty"`
	ErrorCode         string `json:"error_code,omitempty"`
	ScreenshotID      string `json:"screenshot_id,omitempty"`
	Screenshot        string `json:"screenshot,omitempty"`
	RecordingRef      string `json:"recording_ref,omitempty"`
	RecordingOffsetMS *int64 `json:"recording_offset_ms,omitempty"`
}

func (run RunSnapshot) failureEvidence(step StepEvent) *FailureEvidence {
	e := &FailureEvidence{Action: step.Action}
	if step.Error != nil {
		e.ErrorCode = step.Error.Code
	}
	for _, a := range run.Artifacts {
		if a.Kind == ArtifactScreenshot && a.RunID == run.RunID && a.SessionID == step.SessionID && a.StepNo == step.StepNo {
			e.ScreenshotID, e.Screenshot = a.ID, a.SourceRef
			break
		}
	}
	position, err := run.Recording.Locate(run.RunID, step.StepNo, run.Steps)
	if err == nil {
		e.RecordingRef, e.RecordingOffsetMS = position.RecordingRef, &position.OffsetMS
	} else if !errors.Is(err, ErrReplayNotFound) {
		log.Printf("locate failure replay: %v", err)
	}
	return e
}

// JudgeTitle 根据运行状态和实际标题判定任务是否通过。
func JudgeTitle(c TitleCase, events []StepEvent) (Verdict, error) {
	return RunSnapshot{TitleCase: c, Steps: events}.JudgeTitle()
}

// JudgeTitle 使用同一次运行的步骤和已登记产物生成判定。
func (run RunSnapshot) JudgeTitle() (Verdict, error) {
	c := run.TitleCase
	if strings.TrimSpace(c.RunID) == "" ||
		strings.TrimSpace(c.Expected) == "" {
		return Verdict{}, fmt.Errorf("运行编号和预期标题不能为空")
	}

	v := Verdict{TitleCase: c}

	switch c.Status {
	case "succeeded":
		v.Passed = c.passed()

		if !v.Passed {
			v.Reason = fmt.Sprintf(
				"预期 %q，实际 %q",
				c.Expected,
				c.Actual,
			)
		}

	case "failed":
		v.FailureDetail = run.ExecutionFailure()

	default:
		return Verdict{}, fmt.Errorf(
			"运行 %s 的状态 %q 暂不能评测",
			c.RunID,
			c.Status,
		)
	}

	return v, nil
}

func (c TitleCase) passed() bool {
	return c.Status == "succeeded" && c.Actual == c.Expected
}

func (run RunSnapshot) ExecutionFailure() FailureDetail {
	d := FailureDetail{Reason: run.Failure}
	if d.Reason == "" {
		d.Reason = "执行失败，未提供具体原因"
		if run.Status == "blocked" {
			d.Reason = "执行受阻，未提供具体原因"
		}
	}
	steps := StepsForRun(run.Steps, run.RunID)
	if len(steps) == 0 || steps[len(steps)-1].Status != "failed" {
		return d
	}
	last := steps[len(steps)-1]
	d.FailedStep, d.Evidence = last.StepNo, run.failureEvidence(last)
	if last.Error != nil {
		if reason := strings.TrimSpace(last.Error.Code + " " + last.Error.Message); reason != "" {
			d.Reason = reason
		}
	}
	return d
}

// Summary 保存一批任务的评测结果。
type Summary struct {
	Results  []Verdict
	Passed   int
	PassRate float64
}

// EvaluateBatch 依次评测所有用例并统计通过率。
func EvaluateBatch(
	cases []TitleCase,
	events []StepEvent,
) (Summary, error) {
	if len(cases) == 0 {
		return Summary{}, fmt.Errorf("评测用例不能为空")
	}

	var s Summary

	for _, c := range cases {
		v, err := JudgeTitle(c, events)

		if err != nil {
			return Summary{}, err
		}

		s.Results = append(s.Results, v)

		if v.Passed {
			s.Passed++
		}
	}

	s.PassRate = float64(s.Passed) / float64(len(cases))

	return s, nil
}
