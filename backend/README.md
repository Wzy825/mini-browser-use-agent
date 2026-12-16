# Mini Browser Use Agent 后端

第一版使用一个 Go 模块和一个 Gin HTTP 服务。团队共用启动入口，各自维护业务包。需要 Go 1.26 或更高版本。

## 本地启动

默认服务需要可用的 RabbitMQ（通过 `RABBITMQ_URL` 配置）和可写的 SQLite 路径（`DB_PATH` 默认是 `./data/agent.db`）。只验证评测接口时，可直接使用下文的 `-demo` 模式。

在项目根目录打开 PowerShell，执行以下命令。

```powershell
cd backend
go run ./cmd/api
```

保持服务运行，在第二个 PowerShell 窗口验证。

```powershell
Invoke-RestMethod http://127.0.0.1:8080/health
```

返回对象的 `status` 应为 `ok`，表示 HTTP 服务可以接收请求。用 Ctrl+C 停止服务。默认只监听本机；端口被占用时，可在启动窗口设置 `$env:HTTP_ADDR = '127.0.0.1:8081'` 后重新启动，并用新端口验证。

## 运行详情查询接口

默认服务的 `/runs` 使用 SQLite，四个评测查询使用独立的内存存储。任务创建后，执行模块仍需登记评测记录。当前启动入口尚未将真实 Agent 事件写入该存储。

要使用模拟记录，在 `backend` 目录执行 `go run ./cmd/api -demo`，确保监听端口空闲。该模式跳过 SQLite、RabbitMQ 和浏览器初始化，只提供健康检查和四个只读查询，包含同一会话 `session_001` 的两次运行。文件和录像仅提供模拟元数据，没有下载或播放服务。当前仅供本地联调，尚未接入用户鉴权。

在另一个 PowerShell 窗口执行以下请求。将 `run_failed` 替换为 `run_ok` 可查看成功样例。

```powershell
$run = 'http://127.0.0.1:8080/api/runs/run_failed'
Invoke-RestMethod "$run/timeline" | ConvertTo-Json -Depth 5
Invoke-RestMethod "$run/artifacts" | ConvertTo-Json -Depth 5
Invoke-RestMethod "$run/replay?step_no=2"
Invoke-RestMethod "$run/evaluation"
```

四个接口使用 GET，路径前缀为 `/api/runs/{runId}`，按运行编号精确匹配。查询成功时返回 HTTP 200 和 JSON 对象，均包含 `run_id`。已知运行没有步骤或产物时，对应列表为 `[]`。

| 路径后缀 | 返回内容 |
| --- | --- |
| `/timeline` | `steps` 按 `step_no` 升序。每步含 `run_id`、`session_id`、`step_no`、`occurred_at`（RFC 3339）、`action`、`change`、`status`。可选字段为 `element_id`、`target`、`observation` 和 `error`。错误包含 `code`、`message`、`retryable`。 |
| `/artifacts` | `artifacts` 每项含 `artifact_id`、`run_id`、`session_id`、`kind`（`screenshot` 或 `download`）。已知来源时带 `step_no`。不返回本地文件路径。 |
| `/replay?step_no=2` | 必须提供一个十进制步号，范围 1 至 2147483647。返回 `step_no`、录像引用 `recording_ref` 和相对录像开始的毫秒数 `offset_ms`，允许偏移为 0。 |
| `/evaluation` | 返回执行状态 `status`、预期标题 `expected`、实际标题 `actual`、评测结论 `passed`。未通过时有 `reason`，能定位失败步骤时有 `failed_step`。执行成功但标题不符也会返回 `passed: false`。 |

例如，`run_failed` 第 2 步点击超时，对应截图 `artifact_2` 和录像 `demo_failed.mp4` 的第 12250 毫秒。查询该运行的评测结果会得到 HTTP 200。

```json
{
  "run_id": "run_failed",
  "status": "failed",
  "expected": "销售概览",
  "actual": "",
  "passed": false,
  "failed_step": 2,
  "reason": "ACTION_TIMEOUT 点击超时"
}
```

`run_ok` 的第 2 步位于 `demo_ok.mp4` 的第 3000 毫秒，预期和实际标题均为「销售概览」，评测通过。

查询错误返回 JSON，例如 `{"code":"RUN_NOT_FOUND","message":"运行不存在"}`。客户端按 `code` 区分错误。

| HTTP 状态 | code | 含义 |
| --- | --- | --- |
| 400 | `INVALID_STEP_NO` | 步号缺失、重复或格式、范围不正确 |
| 404 | `RUN_NOT_FOUND` | 未找到运行，优先于步号检查 |
| 404 | `REPLAY_NOT_FOUND` | 运行存在，但找不到录像或指定步骤 |
| 409 | `EVALUATION_UNAVAILABLE` | 当前状态或预期值尚不满足评测条件 |
| 500 | `INVALID_REPLAY_DATA` | 录像或步骤时间缺失，或步骤早于录像开始 |
| 500 | `ENCODING_FAILED` | 响应无法编码为 JSON |

四个查询同时支持 HEAD。使用 POST 等不支持的方法时，Gin 返回 HTTP 405。默认服务返回 JSON 错误对象，演示模式返回纯文本。

## 执行模块如何写入运行记录

在同一个 Go 进程里创建一次 `store := &evaluation.RunStore{}`，把该指针传给执行模块，并在现有 `server.NewRouter(server.Deps{...})` 的依赖中加上 `Evaluations: store`，保留 `Runs` 和 `Sessions`。仅测试评测功能时可用 `server.NewRouterWithRuns(store)`。四个 GET 接口在每次请求时读取该运行的最新快照，无需重启。不要为每次任务重新创建存储。

| 调用 | 交接要求 |
| --- | --- |
| `store.Start(runID, sessionID, expected)` | 会话就绪后登记，初始状态为 `running`。同一会话重跑时换用新运行编号。普通任务的预期标题可留空，此时评测查询返回 409。 |
| `store.AppendStep(event)` | 每次动作结束后提交一个 `evaluation.StepEvent`，带运行和会话编号、步号、时间、动作及 `succeeded` 或 `failed`。记录页面变化和实际反馈，失败时附错误。步号范围与回放查询一致，可乱序到达，不可重复。 |
| `store.RegisterArtifact(input)` | `evaluation.ArtifactInput` 提供匹配的运行和会话编号、种类和可读的本地常规文件路径。指定步号时须先写入该步，无法确定来源时用 0。成功返回产物编号。 |
| `store.RegisterRecording(runID, sessionID, recording)` | 每次运行登记一次 `evaluation.Recording`，提供可对外返回的录像引用和真实起始时间。引用中不要包含凭据。 |
| `store.Finish(runID, status, actual)` | 所有步骤写完后提交 `succeeded` 或 `failed` 和实际结果。结束后只能补登记产物和录像，不能修改步骤或最终结果。 |

调用方需检查每次写入返回的错误。运行记录仅保存在内存中，进程退出后丢失。文件只登记引用，录像登记不验证播放。当前没有对外写入接口。

在 `backend` 目录运行 `go test -v ./internal/server -run '^TestLiveRunQueries$'`，可复现[模拟执行与查询流程](internal/server/live_runs_test.go)。同一会话执行两次任务，分别检查标题通过和第 2 步点击超时，并在结束后补登记截图与录像。

## 读代码的顺序

1. `cmd/api/main.go` 读取监听地址，组装并启动 HTTP 服务。
2. `internal/server/router.go` 注册路由。收到 `GET /health` 时，处理函数写回 JSON。
3. `internal/server/runs.go` 处理四个查询，`internal/server/demo.go` 提供可选的模拟数据。
4. `internal/server/live_runs_test.go` 验证任务、会话与评测路由共用一个服务，以及运行记录的动态写入。`internal/server/runs_test.go` 验证演示数据和错误响应。

## 队友怎样接入业务模块

浏览器操作与会话放在 `internal/browser/`，Agent 任务与工作流放在 `internal/agent/`，录制、产物与评测放在 `internal/evaluation/`。各负责人在自己的包内实现。需要向前端提供 HTTP 接口时，在 `internal/server/router.go` 注册路由，并接入对应模块。

开发顺序、模块职责和首轮输入输出样例见 [Agent 开发与联调方案](../docs/Agent开发与联调方案.md)。

## 运行检查

在 `backend` 目录执行。

```powershell
go test ./...
go vet ./...
go build ./...
```
