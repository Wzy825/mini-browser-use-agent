package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"minibrowser/backend/internal/runs"
)

func TestDeleteRunRoute(t *testing.T) {
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	router := NewRouter(Deps{Runs: runs.NewRunHandler(runs.NewRunService(runs.NewSQLiteRunRepository(db)))})

	// 通过真实 Router 创建任务，拿到可删除的 runId。
	createdResponse := httptest.NewRecorder()
	create := httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(`{"goal":"读取标题","startUrl":"https://example.org"}`))
	create.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(createdResponse, create)
	var created runs.CreateRunResponse
	if createdResponse.Code != http.StatusAccepted || json.Unmarshal(createdResponse.Body.Bytes(), &created) != nil {
		t.Fatalf("create run: %d %s", createdResponse.Code, createdResponse.Body.String())
	}

	// 此处使用复数 /runs，防止路由拼写与现有接口不一致。
	deletedResponse := httptest.NewRecorder()
	router.ServeHTTP(deletedResponse, httptest.NewRequest(http.MethodDelete, "/runs/"+created.RunID, nil))
	if deletedResponse.Code != http.StatusNoContent {
		t.Fatalf("delete route: got %d, want 204", deletedResponse.Code)
	}

	getResponse := httptest.NewRecorder()
	router.ServeHTTP(getResponse, httptest.NewRequest(http.MethodGet, "/runs/"+created.RunID, nil))
	if getResponse.Code != http.StatusNotFound {
		t.Fatalf("deleted run detail: got %d, want 404", getResponse.Code)
	}
}
