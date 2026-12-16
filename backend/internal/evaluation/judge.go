package evaluation

import (
	"fmt"
	"strings"
)

// TitleCase 表示一条等待评测的标题读取任务。
type TitleCase struct {
	RunID    string `json:"run_id"`
	Status   string `json:"status"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// Verdict 表示一条任务的评测结论。
type Verdict struct {
	TitleCase
	Passed     bool   `json:"passed"`
	FailedStep int    `json:"failed_step,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// JudgeTitle 根据运行状态和实际标题判定任务是否通过。
func JudgeTitle(c TitleCase, events []StepEvent) (Verdict, error) {
	if strings.TrimSpace(c.RunID) == "" ||
		strings.TrimSpace(c.Expected) == "" {
		return Verdict{}, fmt.Errorf("运行编号和预期标题不能为空")
	}

	v := Verdict{TitleCase: c}

	switch c.Status {
	case "succeeded":
		v.Passed = c.Actual == c.Expected

		if !v.Passed {
			v.Reason = fmt.Sprintf(
				"预期 %q，实际 %q",
				c.Expected,
				c.Actual,
			)
		}

	case "failed":
		v.Reason = "执行失败，未提供具体原因"

		steps := StepsForRun(events, c.RunID)

		if len(steps) == 0 ||
			steps[len(steps)-1].Status != "failed" {
			return v, nil
		}

		last := steps[len(steps)-1]

		v.FailedStep = last.StepNo

		if last.Error != nil {
			reason := strings.TrimSpace(
				last.Error.Code + " " + last.Error.Message,
			)

			if reason != "" {
				v.Reason = reason
			}
		}

	default:
		return Verdict{}, fmt.Errorf(
			"运行 %s 的状态 %q 暂不能评测",
			c.RunID,
			c.Status,
		)
	}

	return v, nil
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
