package browser

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// 与 internal/evaluation.StepEvent 的字段/类型保持一致，他那边改时要同步这里。
type evalShape struct {
	RunID       string       `json:"run_id"`
	SessionID   string       `json:"session_id"`
	StepNo      int          `json:"step_no"`
	OccurredAt  time.Time    `json:"occurred_at"`
	Action      string       `json:"action"`
	ElementID   string       `json:"element_id"`
	Change      string       `json:"change"`
	Target      string       `json:"target"`
	Status      string       `json:"status"`
	Observation string       `json:"observation"`
	Error       *StepErrorIn `json:"error"`
}

type StepErrorIn struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func TestStepEventDecodesIntoEvaluationShape(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 12, 0, time.UTC)

	ok := ActResp{RunID: "run_001", SessionID: "session_001", StepNo: 2, Status: ActOK, Change: ChangeNavigated}
	ev, err := ok.ToStepEvent(at, Action{Type: ActionClick, ElementID: "204"}, "查看详情", "标题变为销售概览", "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(ev)
	var dst evalShape
	if err := json.Unmarshal(b, &dst); err != nil {
		t.Fatalf("成功事件解不进评测结构：%v\njson=%s", err, b)
	}
	if dst.StepNo != 2 || dst.Status != "succeeded" || dst.Action != "click" || dst.OccurredAt.IsZero() || dst.Target != "查看详情" {
		t.Fatalf("成功事件解出来不对：%+v", dst)
	}

	bad := ActResp{RunID: "run_001", SessionID: "session_001", StepNo: 3, Status: ActFailed,
		Error: NewActionError(ErrTimeout, "点击超时")}
	ev2, err := bad.ToStepEvent(at, Action{Type: ActionClick, ElementID: "207"}, "提交", "", "")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := json.Marshal(ev2)
	var dst2 evalShape
	if err := json.Unmarshal(b2, &dst2); err != nil {
		t.Fatalf("失败事件解不进评测结构：%v\njson=%s", err, b2)
	}
	if dst2.Status != "failed" || dst2.Error == nil || dst2.Error.Code != ErrTimeout {
		t.Fatalf("失败事件解出来不对：%+v", dst2)
	}
}

func TestActRespRejectsUnknownCode(t *testing.T) {
	r := ActResp{StepNo: 1, Status: ActFailed,
		Error: &ActionError{Code: "NOT_A_REAL_CODE", Message: "x", Retryable: false}}
	if err := r.Validate(); err == nil {
		t.Fatal("未登记的错误码必须被拒绝")
	}
}

func TestToStepEventNeedsRealAction(t *testing.T) {
	r := ActResp{StepNo: 1, Status: ActOK, Change: ChangeNoChange}
	if _, err := r.ToStepEvent(time.Now(), Action{}, "", "", ""); err == nil {
		t.Fatal("空 Action 必须报错")
	}
	_ = errors.New // 占位，避免误删 import
}
