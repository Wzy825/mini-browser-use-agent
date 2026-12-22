package runs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// FakeRunRepository 模拟数据库操作。
type FakeRunRepository struct {
	run       *Run
	message   *OutboxMessage
	createErr error
	getErr    error
	deleted   bool
}

// Create 模拟创建 Run。
func (r *FakeRunRepository) Create(
	ctx context.Context,
	run *Run,
) error {
	if r.createErr != nil {
		return r.createErr
	}

	r.run = run
	return nil
}

// CreateWithOutbox 模拟在同一事务中创建 Run 和 Outbox 消息。
func (r *FakeRunRepository) CreateWithOutbox(
	ctx context.Context,
	run *Run,
	message *OutboxMessage,
) error {
	if r.createErr != nil {
		return r.createErr
	}

	r.run = run
	r.message = message
	return nil
}

// UpdateSession 模拟更新浏览器 Session。
func (r *FakeRunRepository) UpdateSession(
	ctx context.Context,
	runID string,
	session *Session,
) error {
	if r.run == nil || r.run.RunID != runID {
		return ErrRunNotFound
	}

	r.run.Session = session
	return nil
}

// GetByID 模拟根据 RunID 查询 Run。
func (r *FakeRunRepository) GetByID(
	ctx context.Context,
	runID string,
) (*Run, error) {
	if r.getErr != nil {
		return nil, r.getErr
	}

	if r.run == nil || r.run.RunID != runID || r.deleted {
		return nil, ErrRunNotFound
	}

	return r.run, nil
}

// UpdateStatus 模拟更新 Run 状态。
func (r *FakeRunRepository) UpdateStatus(
	ctx context.Context,
	runID string,
	status RunStatus,
) error {
	if r.run == nil || r.run.RunID != runID {
		return ErrRunNotFound
	}

	r.run.Status = status
	return nil
}

// UpdateExecutionResult 模拟保存 Agent 执行结果。
func (r *FakeRunRepository) UpdateExecutionResult(
	ctx context.Context,
	runID string,
	status RunStatus,
	result string,
	executionError *string,
) error {
	if r.run == nil || r.run.RunID != runID {
		return ErrRunNotFound
	}

	r.run.Status = status
	r.run.Result = result

	if executionError != nil {
		r.run.Error = &RunError{
			Code:    string(status),
			Message: *executionError,
		}
	} else {
		r.run.Error = nil
	}

	return nil
}

// List 模拟查询所有 Run。
func (r *FakeRunRepository) List(
	ctx context.Context,
) ([]RunListItem, error) {
	items := make([]RunListItem, 0)

	if r.run == nil || r.deleted {
		return items, nil
	}

	items = append(items, RunListItem{
		RunID:     r.run.RunID,
		Goal:      r.run.Goal,
		StartURL:  r.run.StartURL,
		Status:    r.run.Status,
		CreatedAt: r.run.CreatedAt,
	})

	return items, nil
}

func (r *FakeRunRepository) DeleteWithOutbox(ctx context.Context, runID string, message *OutboxMessage) error {
	if r.run == nil || r.run.RunID != runID || r.deleted {
		return ErrRunNotFound
	}
	r.deleted = true
	r.message = message
	return nil
}

// 创建测试用的 Gin Router。
func setupTestRouter(repo *FakeRunRepository) *gin.Engine {
	gin.SetMode(gin.TestMode)

	service := NewRunService(repo)
	handler := NewRunHandler(service)

	router := gin.New()

	router.POST("/runs", handler.CreateRun)
	router.GET("/runs/:runId", handler.GetRun)
	router.DELETE("/runs/:runId", handler.DeleteRun)

	return router
}

func TestRunHandler_DeleteRun(t *testing.T) {
	repo := &FakeRunRepository{run: &Run{RunID: "run_1"}}
	router := setupTestRouter(repo)
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/runs/run_1", http.StatusNoContent},
		{"/runs/run_1", http.StatusNotFound},
		{"/runs/unknown", http.StatusNotFound},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, tc.path, nil))
		if response.Code != tc.want {
			t.Fatalf("DELETE %s: got %d, want %d", tc.path, response.Code, tc.want)
		}
	}
}

// 测试 POST /runs。
func TestRunHandler_CreateRun(t *testing.T) {
	tests := []struct {
		name           string
		body           string
		createErr      error
		expectedStatus int
	}{
		{
			name: "创建成功",
			body: `{
				"goal": "打开网页",
				"startUrl": "https://example.com"
			}`,
			expectedStatus: http.StatusAccepted,
		},
		{
			name:           "JSON 格式错误",
			body:           `{"goal":`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "Goal 为空",
			body: `{
				"goal": "",
				"startUrl": "https://example.com"
			}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "StartURL 不合法",
			body: `{
				"goal": "打开网页",
				"startUrl": "invalid-url"
			}`,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name: "数据库创建失败",
			body: `{
				"goal": "打开网页",
				"startUrl": "https://example.com"
			}`,
			createErr:      errors.New("database error"),
			expectedStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &FakeRunRepository{
				createErr: tt.createErr,
			}

			router := setupTestRouter(repo)

			req := httptest.NewRequest(
				http.MethodPost,
				"/runs",
				strings.NewReader(tt.body),
			)
			req.Header.Set("Content-Type", "application/json")

			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, req)

			if recorder.Code != tt.expectedStatus {
				t.Fatalf(
					"expected status %d, got %d, body: %s",
					tt.expectedStatus,
					recorder.Code,
					recorder.Body.String(),
				)
			}

			if tt.expectedStatus == http.StatusAccepted {
				if repo.run == nil {
					t.Fatal("expected run to be persisted")
				}

				if repo.message == nil {
					t.Fatal("expected outbox message to be persisted")
				}

				if repo.run.Goal != "打开网页" {
					t.Fatalf("unexpected goal: %s", repo.run.Goal)
				}

				if repo.message.RunID != repo.run.RunID {
					t.Fatal("outbox RunID does not match Run")
				}

				if repo.message.Status != OutboxStatusPending {
					t.Fatalf(
						"expected outbox status pending, got %s",
						repo.message.Status,
					)
				}
			}
		})
	}
}

// 测试 GET /runs/:runId。
func TestRunHandler_GetRun(t *testing.T) {
	tests := []struct {
		name           string
		run            *Run
		getErr         error
		runID          string
		expectedStatus int
	}{
		{
			name: "查询成功",
			run: &Run{
				RunID:     "run_001",
				Status:    RunStatusPending,
				Steps:     make([]Step, 0),
				CreatedAt: time.Now().UTC(),
			},
			runID:          "run_001",
			expectedStatus: http.StatusOK,
		},
		{
			name:           "Run 不存在",
			runID:          "run_002",
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "数据库查询失败",
			getErr:         errors.New("database error"),
			runID:          "run_001",
			expectedStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &FakeRunRepository{
				run:    tt.run,
				getErr: tt.getErr,
			}

			router := setupTestRouter(repo)

			req := httptest.NewRequest(
				http.MethodGet,
				"/runs/"+tt.runID,
				nil,
			)

			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, req)

			if recorder.Code != tt.expectedStatus {
				t.Fatalf(
					"expected status %d, got %d, body: %s",
					tt.expectedStatus,
					recorder.Code,
					recorder.Body.String(),
				)
			}
		})
	}
}
