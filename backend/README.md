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

默认服务把同一个 SQLite 仓库传给任务服务和 `server.Deps.History`。任务创建后即可查询时间轴。Python 执行模块通过 `BrowserToolsClient` 调用会话和动作接口，浏览器回执自动进入任务详情与评测查询。

要使用模拟记录，在 `backend` 目录执行 `go run ./cmd/api -demo`，确保监听端口空闲。该模式跳过 SQLite、RabbitMQ 和浏览器初始化，提供健康检查、测评概览和四个单次运行查询，包含同一会话 `session_001` 的两次运行。文件和录像仅提供模拟元数据，没有下载或播放服务。当前仅供本地联调，尚未接入用户鉴权。

### 测评概览

`GET /api/evaluations` 一次返回所有未删除任务的轻量历史和汇总。前端在 `/evaluation` 按执行状态、测评结论和失败分类筛选并分页，筛选仅改变列表。正式服务按创建时间倒序返回，概览不含截图、错误原文或页面标题。

`blocked` 需要区分等待和最终受阻。等待人工协助或审批时，列表项保留 `status: "blocked"`，并返回 `wait_reason`（`human` 或 `approval`，对应任务详情的 `waitReason`）。此时只计入任务总数，`passed` 和 `duration_ms` 均为 null，不返回 `category`。恢复后按最终结果统计一次。最终受阻时省略 `wait_reason`，归类为“执行受阻”，有有效时间记录时计入平均耗时，不计入标题评测通过率。

| 指标 | 口径 |
| --- | --- |
| 任务总数 | `items.length`，含未结束任务。每项含 `run_id`、`status`、`passed`、`duration_ms`，可选 `goal`、`created_at`、`wait_reason`、`category` |
| 执行成功率 | `succeeded / finished`。已结束包括 succeeded、failed 和最终受阻的 blocked |
| 测评通过率 | `passed / evaluated`。与单条标题评测一致，无法判定时条目的 `passed` 为 null，不计入分母。分母为零时两个比率均显示为“—” |
| 平均执行耗时 | `average_ms` 为 `timed` 条有效记录的平均毫秒数。从首次进入运行中到最终结束，不含排队，包含中途等待时间。无样本时为 null |
| 失败分类 | `categories` 按类别计数。执行失败按最终失败步骤的动作和错误码分类，无法定位时归入其他执行失败。受阻和标题不符各自单列，每条任务至多计一次 |

SQLite 启动时增建 `run_execution_starts` 表和 `record_execution_start` 触发器，首次从 pending 变为 running 时保存起点。原有表及记录保留，无需回填。旧任务缺少起点、时间倒置以及演示模式的耗时为 null。回退旧版时可以保留新增对象。

### 单次运行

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
| `/evaluation` | 返回执行状态 `status`、预期标题 `expected`、实际标题 `actual`、评测结论 `passed`。未通过时有 `reason`，能定位失败步骤时有 `failed_step` 和 `evidence`。执行成功但标题不符也会返回 `passed: false`。 |

例如，`run_failed` 第 2 步点击超时，对应截图 `artifact_2` 和录像 `demo_failed.mp4` 的第 12250 毫秒。查询该运行的评测结果会得到 HTTP 200。

```json
{
  "run_id": "run_failed",
  "status": "failed",
  "expected": "销售概览",
  "actual": "",
  "passed": false,
  "failed_step": 2,
  "reason": "ACTION_TIMEOUT 点击超时",
  "evidence": {
    "action": "click",
    "error_code": "ACTION_TIMEOUT",
    "screenshot_id": "artifact_2",
    "recording_ref": "demo_failed.mp4",
    "recording_offset_ms": 12250
  }
}
```

示例截图只有编号。若截图登记了公开的 `source_ref`，`evidence.screenshot` 会返回该地址。录像未就绪或时间异常时省略录像字段，仍可查看失败原因和已有截图。产物补登记后，重新请求评测即可看到新证据。批量评测的完整报告和中断报告都会在 `Results` 中保留查询当时的证据。

`run_ok` 的第 2 步位于 `demo_ok.mp4` 的第 3000 毫秒，预期和实际标题均为「销售概览」，评测通过。

查询错误返回 JSON，例如 `{"code":"RUN_NOT_FOUND","message":"运行不存在"}`。客户端按 `code` 区分错误。

| HTTP 状态 | code | 含义 |
| --- | --- | --- |
| 400 | `INVALID_STEP_NO` | 步号缺失、重复或格式、范围不正确 |
| 404 | `RUN_NOT_FOUND` | 未找到运行，优先于步号检查 |
| 404 | `REPLAY_NOT_FOUND` | 运行存在，但找不到录像或指定步骤 |
| 409 | `EVALUATION_UNAVAILABLE` | 任务尚未成功或失败、创建时未设预期标题，或成功任务缺少实际标题。响应含 `run_id`、`status`、`message`，不返回通过判定。等待人工协助或审批时附 `wait_reason`，仅执行失败或最终受阻时附 `failure`（原因 `reason` 及可选的 `failed_step`、`evidence`） |
| 500 | `INVALID_REPLAY_DATA` | 录像或步骤时间缺失，或步骤早于录像开始 |
| 500 | `ENCODING_FAILED` | 响应无法编码为 JSON |
| 500 | `RUN_HISTORY_ERROR` | 运行记录读写失败 |

四个查询同时支持 HEAD。使用 POST 等不支持的方法时，Gin 返回 HTTP 405。默认服务返回 JSON 错误对象，演示模式返回纯文本。

## 执行模块如何写入运行记录

1. `POST /runs` 接收 `goal` 和 `startUrl`。标题用例另传 `expectedTitle`，仅写入本地评测表，不发给模型。普通任务省略该字段，仍可查询时间轴，标题评测返回 409。
2. 在 `POST /api/v1/sessions` 中携带任务的 `run_id`。复用会话时，新任务第一次调用 `/observe` 或 `/act` 会绑定该会话。一个运行只能绑定一个会话。独立建会话可省略运行编号。
3. 每次 `/observe` 或 `/act` 使用已创建的 `run_id` 和新的正整数 `step_no`，两类请求共用步号序列。执行前先占用步号，重复步号、跨会话或已结束的运行返回 409 `RUN_CONFLICT`，未知运行返回 404。客户端断开后服务仍尝试保存回执。遇到写入错误先核对页面及时间轴，未确认动作结果前避免重复点击。
4. Worker 先发送 running，待所有回执返回再发送 completed 或 failed。按步号取最后一次成功的 observe、open 或 click 返回的页面标题。成功任务缺少该标题时返回 409，不回退到更早的页面或从 Agent 的结果文本猜测标题。失败步的错误码、消息和重试标记随时间轴保存。任务错误消息与末步一致时，详情使用该步的具体错误码。
5. 动作回执可带 screenshot 或 download 类型的 `artifacts`。文件提供方也可以调用 `repo.RegisterStepArtifact(ctx, runID, sessionID, step, kind, ref)` 补登记，录像完成后调用 `repo.RegisterRecording(ctx, runID, sessionID, recording)`。引用限无凭据、无查询串和片段的 HTTP(S) 地址或站内绝对路径。文件提供方负责保证可读取，评测服务仅保存引用，不代取、不合成录像。产物查询通过 `source_ref` 返回地址。

首次启动自动补建 `run_expectations`、`run_step_details`、`run_assets` 和 `run_screenshots`，保留已有任务和步骤。升级前可在停服后备份 SQLite 文件。回退旧版本可保留新增表，旧服务无法提供新截图的读取接口。

### 下载与按步回放

正式服务在 `MBA_ARTIFACTS_DIR`（默认 `./data/artifacts`）保存浏览器文件。进入测评中心的「执行产物」可下载当前运行已登记的文件。服务按下载目标、主帧和 Chrome 下载编号核对来源。复用会话时，迟到、来源不明或同一地址有多次重叠请求的下载可能无法归档。需要完整下载记录的任务建议使用独立会话。

手动停止、自动回收或正常关闭服务时，单一运行的会话完成编码后登记录像。多个运行共用会话时，整段录像包含不同任务的画面，不向任一运行提供。每步截图和可确认来源的下载仍按运行保存。

在「执行时间线」选择「定位回放」。MP4 可直接跳转，支持 `ImageDecoder` 的浏览器可显示 GIF 对应帧。无法定位时可查看完整录像或下载原文件。录像按每秒 4 帧采样，最多 600 帧，并受 64 MiB 原始帧上限约束。未录到的步骤可能超出录像时长。

Go 服务优先使用 `MBA_FFMPEG` 指定的可执行文件或 PATH 上的 `ffmpeg`，需要支持 `libx264`。未找到或编码失败时自动使用内置 GIF 编码器。开始录制时立即采样首帧，以覆盖耗时不足一个采样周期的任务。

在 `backend` 目录运行以下命令，使用临时数据库和本机无头 Chrome 复测慢响应下载、录像回收和跨运行隔离。

```powershell
$env:MBA_TEST_CHROME='1'
go test -count=1 -v ./internal/server -run '^Test(ChromeDelayedDownloadIsolation|SessionRecordingArchive)$'
```

### 保存失败截图

默认关闭。在可信本地环境启动正式服务前设置 `$env:MBA_CAPTURE_FAILURES='1'`。截图可能包含页面隐私，当前接口没有用户鉴权。关闭采集只影响新步骤，历史图片仍可读取，随对应产物删除而清除。数据库和备份都应按敏感数据保管。

开启后，服务在保存失败的 observe、open 或 click 回执后，通过 Chrome 截取当前视口。已有截图时保留原引用。单张 JPEG 上限 4 MiB，采集与归档共用 3 秒超时。截图失败会记录日志，原始步骤错误照常返回。为避免下一步改变页面，同一会话的并发 observe 或 act 返回 409 `RUN_CONFLICT`，请按顺序调用。

通过 `/api/runs/{runId}/artifacts` 返回的 `source_ref` 读取图片。末步失败且评测可用时，`evidence.screenshot` 指向同一地址。成功执行但标题不符不会触发截图。演示模式不采集图片。

在 `backend` 目录运行以下命令，会用临时数据库和无头 Chrome 验证会话结束后图片仍能解码、运行隔离和写入回滚。测试直接传入 Worker 状态，无需模型和 RabbitMQ。

```powershell
$env:MBA_TEST_CHROME='1'
go test -count=1 -v ./internal/server -run 'FailureScreenshot|ExclusiveStep'
```

### 验证与批量评测

在 `backend` 下运行 `go test -count=1 -v ./internal/server -run '^TestExecutionHistory$'`。在 PowerShell 设置 `$env:MBA_TEST_CHROME='1'` 后重跑，会额外启动独立无头浏览器和本机测试页。测试直接向 Go 服务传入 Worker 状态，不依赖 RabbitMQ、模型密钥或已有数据库。

仓库提供[两条固定标题用例](internal/server/testdata/evaluation/cases.json)和[本地测试页](internal/server/testdata/evaluation/site/index.html)。下面的命令均从 `backend` 目录运行。

**本地复测五个场景**。测试会自动启动随机端口的本地网页、独立无头浏览器和临时 SQLite。它通过 Go 服务提交任务和读取判定，用固定动作及状态通知替代模型决策和 Worker，不需要 API 密钥或 RabbitMQ。

```powershell
$env:MBA_TEST_CHROME = '1'
go test -count=1 -v ./internal/server -run '^TestFixedEvaluationCases$'
```

| 场景 | 预期 |
| --- | --- |
| 读取首页标题 | 返回“报表首页”且评测通过 |
| 点击“查看详情” | 返回“销售概览”且评测通过 |
| 第 2 步打开本地缺失页（HTTP 404） | 定位第 2 步，返回 `navigation_failed` 和截图 |
| 第 2 步点击不存在的元素 | 定位第 2 步，返回 `not_found` 和截图 |
| 刻意设置错误的预期标题 | 执行成功，评测不通过，无虚构失败步骤 |

后三条只在隔离测试中执行，不纳入正式批次。打开缺失页覆盖 `open` 动作失败，起始地址不可达需单独联调。

**真实 Agent 跑批**。先启动正式 Go API、RabbitMQ 和配置好模型的 Python Worker。浏览器应能访问测试页所在机器的本地端口。在一个终端启动静态服务，只暴露页面目录，避免公开预期结果。

```powershell
python -m http.server 8765 --bind 127.0.0.1 --directory ./internal/server/testdata/evaluation/site
```

在另一个终端发起两条正常用例。此命令会创建真实任务，可能产生模型调用费用。若浏览器运行在其他主机上，请在浏览器所在环境启动测试页服务。

```powershell
go run ./cmd/evaluate -api http://127.0.0.1:8080 -timeout 2m ./internal/server/testdata/evaluation/cases.json
```

命令依次创建任务，按运行编号轮询并输出 JSON 汇总。超时只停止等待，不取消已创建的任务。编译后的程序退出码 0 表示全通过，1 表示有判定未通过，2 表示参数、接口或等待错误。

任务等待人工协助或审批（`blocked` 且 `waitReason` 为 `human` 或 `approval`），以及人工接管期间（`paused` 且 `waitReason` 为 `takeover`），命令只轮询原运行，不自动接管、批准或恢复。等待时间计入同一条用例的 `-timeout`。恢复后只按最终判定统计一次。

用例判定未通过时继续执行下一条。最终受阻、取消、普通暂停、等待超时或接口出错时停止提交后续用例，运行编号和原因写入标准错误流。若已有判定，标准输出保留这些结果，并在 JSON 中增加 `Partial: true` 和计划用例数 `Total`。没有任何判定时不输出报告。

完整报告和中断报告都只统计本批次已有判定的 `Results`。

- `Passed` 为通过数，`PassRate` 为 `Passed / len(Results)`。若计划 4 条，前两条一条通过、一条未通过，第 3 条超时，则报告保留 2 条结果，通过率为 0.5。
- 单条结果中的 `duration_ms` 与概览一致，从首次开始执行到任务结束，不含排队，包含中途等待。缺少时间记录或时间倒置时省略。有效的 0 毫秒计入样本。
- `Timed` 是有耗时的判定数，`AverageMS` 是这些样本的平均毫秒数，无样本时为 `null`。
- `Categories` 按测评中心的分类汇总未通过的用例。标题不符单列，执行失败沿用末步证据的动作和错误码，无法定位时归入“其他执行失败”。

### 独立内存测试

仅测试内存评测功能时可用 `server.NewRouterWithRuns(store)`。下列调用适用于同一份 `evaluation.RunStore`，无需在 SQLite 模式下重复调用。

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
