package runs

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"minibrowser/backend/internal/agent"
)

func TestApprovalThroughOutbox(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewSQLiteRunRepository(db)
	svc := NewRunService(repo)
	ctx := context.Background()
	run, err := svc.CreateRun(ctx, CreateRunRequest{Goal: "submit", ConfirmSensitive: true})
	if err != nil {
		t.Fatal(err)
	}
	id := run.RunID
	if err = repo.UpdateStatus(ctx, id, RunStatusRunning); err != nil {
		t.Fatal(err)
	}
	approval, desc := "approval_1", "Submit form"
	evt := agent.AgentControlEvent{MessageID: "e1", RunID: id, Event: agent.ControlEventApprovalRequired, ApprovalID: &approval, Action: "click", Description: &desc}
	for range 2 {
		if err = svc.HandleControlEvent(ctx, evt); err != nil {
			t.Fatal(err)
		}
	}
	detail, err := svc.GetRun(ctx, id)
	if err != nil || detail.Status != RunStatusBlocked || detail.Approval.ApprovalID != approval || !detail.ConfirmSensitive {
		t.Fatal(detail, err)
	}
	if _, err = svc.RequestControl(ctx, id, agent.ControlActionResume); !errors.Is(err, ErrExecutionResultConflict) {
		t.Fatal(err)
	}
	first, err := svc.requestDecision(ctx, id, agent.ControlActionApprove, &approval, nil)
	if err != nil {
		t.Fatal(err)
	}
	again, err := svc.requestDecision(ctx, id, agent.ControlActionApprove, &approval, nil)
	if err != nil || first != again {
		t.Fatal(again, err)
	}
	if _, err = svc.requestDecision(ctx, id, agent.ControlActionReject, &approval, nil); !errors.Is(err, ErrExecutionResultConflict) {
		t.Fatal(err)
	}
	confirmed := agent.AgentControlEvent{MessageID: "e2", RunID: id, Event: agent.ControlEventResumed, RequestID: &first, ApprovalID: &approval}
	if err = svc.HandleControlEvent(ctx, confirmed); err != nil {
		t.Fatal(err)
	}
	detail, err = svc.GetRun(ctx, id)
	if err != nil || detail.Status != RunStatusRunning || detail.PendingAction != nil || detail.Approval != nil {
		t.Fatal(detail, err)
	}
	if err = repo.UpdateExecutionResult(ctx, id, RunStatusSucceeded, "done", nil); err != nil {
		t.Fatal(err)
	}
	evt.MessageID = "late"
	if err = svc.HandleControlEvent(ctx, evt); err != nil {
		t.Fatal(err)
	}
	detail, err = svc.GetRun(ctx, id)
	if err != nil || detail.Status != RunStatusSucceeded || detail.Approval != nil {
		t.Fatal(detail, err)
	}
}

func TestWorkflowHistoryPreservesParameters(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewSQLiteRunRepository(db)
	h := NewRunHandler(NewRunService(repo))
	engine := gin.New()
	engine.POST("/workflows/:workflowId/runs", h.RunWorkflow)
	for _, url := range []string{"https://example.org", "https://example.com"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/workflows/page-title/runs", strings.NewReader(`{"parameters":{"startUrl":"`+url+`"}}`))
		engine.ServeHTTP(w, req)
		if w.Code != 202 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	items, err := repo.WorkflowRuns(context.Background(), pageTitleWorkflow)
	if err != nil || len(items) != 2 || items[0].RunID == items[1].RunID || items[0].Parameters["startUrl"] == items[1].Parameters["startUrl"] {
		t.Fatal(items, err)
	}
	msgs, err := repo.GetPendingMessages(context.Background(), 3)
	if err != nil || len(msgs) != 2 {
		t.Fatal(msgs, err)
	}
}
