# Mini Browser Use Agent 一期接口方案 v0.2

首轮接口约定已由提供方和调用方确认，开发及联调以 v0.2 为准。

## 1. 入口与标识

React 通过 Axios 调 Go HTTP API。任务详情路由为 `/runs/:runId`，浏览器管理路由为 `/sessions/:sessionId`。两页共用 `BrowserPreview`。浏览器画面连接状态由组件管理，任务状态由 Go 提供。

任务模块生成 `runId`，浏览器模块生成 `sessionId`。由任务模块维护运行与会话的关联。同一会话可以关联不同时段的运行，步骤和产物必须按运行归档。对前端的 JSON 暂用 camelCase，浏览器及评测内部暂用 snake_case，由任务 HTTP 层转换。时间采用 UTC RFC 3339，时长用毫秒。

首轮用例是在团队受控测试页点击「查看详情」并读取标题。预期「销售概览」由评测用例保存。首轮先验收真实预览，再验收 Agent 结果和失败记录。

## 2. React ↔ Agent 任务

### 创建任务

`POST /runs`，由罗权负责。请求示例：

```json
{"goal":"点击查看详情并读取标题","startUrl":"https://example.test/demo"}
```

两字段首轮必填，地址使用联调测试页，例如上面的占位地址。成功返回 HTTP 202 和 `{"runId":"run_001","status":"pending"}`。前端通过运行编号进入详情。缺少字段或地址格式错误时返回 HTTP 400，例如 `{"error":{"code":"INVALID_INPUT","message":"请输入有效的测试页地址"}}`。

### 查询任务详情

创建标题评测任务时在请求体中传入 `expectedTitle`，普通任务可省略。运行创建后通过 `GET /api/runs/{runId}/timeline` 查询步骤。步骤错误可从详情的 `steps[].error` 或时间轴的 `steps[].error` 读取，包含 `code`、`message` 和 `retryable`。

通过 `GET /api/runs/{runId}/evaluation` 查询判定。实际标题来自按步号排序的最后一次成功观察或动作回执。状态尚未到达 `succeeded` 或 `failed`、缺少预期标题、成功运行缺少实际标题时返回 409 `EVALUATION_UNAVAILABLE`，前端可展示 `message`。有预期标题时，标题不符或执行失败均返回 200 和 `passed: false`。具体调用和复测见[后端接入说明](../backend/README.md#执行模块如何写入运行记录)。

`GET /api/evaluations` 汇总未删除的任务。若任务详情为 `blocked` 且 `waitReason` 为 `human` 或 `approval`，概览条目和单次评测的 409 响应保留 `status: "blocked"` 并附 `wait_reason`。等待期间只计入任务总数，不计入 `finished`、失败分类或耗时统计，单次评测不附 `failure`。恢复后按最终结果统计一次。最终受阻的 `blocked` 无 `wait_reason`，计入 `finished` 和“执行受阻”分类，有有效耗时才参与平均，单次评测返回 409 并附 `failure`。两种 `blocked` 均不参与标题评测通过率计算。

单次评测的 200 响应可带 `duration_ms`，与概览使用同一执行耗时，单位为毫秒。计时从首次进入运行态开始，包含中途等待，不含排队。零为有效值，时间缺失或倒置时省略。批量命令在 `Results` 中保留该值，按本批已有判定汇总 `Timed`、`AverageMS` 和失败分类 `Categories`。

执行失败或最终受阻时，仅当按步号排序的最后一步也失败，才关联 `failed_step` 和 `evidence`。200 响应将证据放在顶层，409 响应放在 `failure` 中。标题不符、没有步骤或末步成功时均不关联失败证据。

| `evidence` 字段 | 取值规则 |
| --- | --- |
| `action`、`error_code` | 失败步骤的操作类型和错误码，缺失的字段省略。 |
| `screenshot_id`、`screenshot` | 取同一运行、会话和步号下最先登记的截图。返回产物编号和可用的 `source_ref`，不返回本地路径。无公开引用时只返回编号，无截图时两项均省略。 |
| `recording_ref`、`recording_offset_ms` | 与该步骤的回放接口使用同一录像和毫秒偏移，0 表示录像起点。无录像或无法定位时两项均省略，不影响判定。 |

正式服务可[开启失败截图](../backend/README.md#保存失败截图)，默认关闭。开启后，同一会话的 `observe`、`act` 需串行调用，重叠请求返回 409 `RUN_CONFLICT`。截图采集失败不改变原始步骤结果。

`GET /api/runs/{runId}/artifacts` 返回该运行的 `artifacts`。内置截图的 `source_ref` 为 `/api/runs/{runId}/artifacts/screenshots/{step}`。该地址支持 GET 和 HEAD，成功返回 200、`image/jpeg` 和 `Cache-Control: private, no-store`。步号范围为 1 至 2147483647，非法步号返回 400 `INVALID_STEP_NO`，该运行与步号没有内置图片时返回 404 `SCREENSHOT_NOT_FOUND`。会话停止不影响读取。

`GET /runs/{runId}`，由罗权负责。查到任务返回 HTTP 200，找不到返回 HTTP 404 与 `RUN_NOT_FOUND`。请求失败由 HTTP 状态表示，任务执行失败由响应体里的任务状态表示。

| 情形 | 响应要点 | 页面表现 |
| --- | --- | --- |
| 启动中 | `status: "pending"`，`session: null` 或会话仍处于 `starting`，`steps: []` | 显示启动中，继续查同一个运行。 |
| 会话就绪 | `session.status: "ready"`，含 `sessionId` 与 `previewUrl` | 预览组件建立连接。任务是否运行由顶层 `status` 决定。 |
| 启动失败 | `status: "failed"`，错误包含 `BROWSER_START_TIMEOUT` 等代码及用户提示。若已分配会话，可保留会话编号并标失败。 | 显示失败原因，停止等待预览。 |
| 任务结束 | `succeeded` 时提供 `result`，`failed` 时提供 `error`，保留执行步骤。 | 展示结果或失败细节。 |

```json
{
  "runId": "run_001",
  "status": "running",
  "session": {
    "sessionId": "session_001",
    "status": "ready",
    "previewUrl": "wss://example.test/api/v1/sessions/session_001/live?token=example"
  },
  "steps": [
    {
      "step": 1,
      "occurredAt": "2026-12-06T10:00:00Z",
      "action": "open",
      "status": "succeeded",
      "summary": "已打开测试页"
    }
  ]
}
```

`steps` 无数据时返回空数组，首轮每次返回已记录步骤，按步号升序。同一运行内步号稳定。示例终态结果为 `"result":{"title":"销售概览"}`。前端首轮拟每 1 秒查询一次，避免请求重叠，切换页面或任务结束时停止。刷新时从 URL 读取原运行编号重新查询。预览断线后仍可查询任务状态。

### 暂停、恢复与人工接管

`POST /runs/{runId}/actions`，由罗权提供并与阮永斌协调。请求如 `{"action":"pause"}`。暂定操作为 `pause`、`resume`，接管纳入 MVP 后再启用 `takeover`、`release`。恢复使用原运行编号。

| 操作 | 允许的状态与条件 | 生效后 |
| --- | --- | --- |
| `pause` | 运行中，Agent 持有控制权 | `paused` |
| `resume` | 已暂停，控制权未交给用户 | `running` |
| `takeover` | 运行中或已暂停，会话可用 | Agent 已暂停且用户获得输入权限 |
| `release` | 当前用户持有控制权 | 撤销人工输入权限，Agent 恢复执行 |

异步受理返回 HTTP 202 和 `{"runId":"run_001","action":"pause","accepted":true}`。前端以详情返回的实际状态为准，等待期间禁用重复操作。状态不允许时返回 HTTP 409 和 `INVALID_RUN_STATE`。接管需要详情返回控制方，前端收到确认后才开放键鼠。归还时先撤销人工控制，再恢复 Agent。若后端另拟同步响应或控制通道，联调前统一。

## 3. Agent ↔ 浏览器操作与会话

罗权通过下列浏览器组草案申请会话并执行动作。任务流程中的会话由任务模块申请，独立浏览器页可通过公开的会话接口管理会话。Python AgentExecute 和 Go 之间的调用方式待后端确认。

| 浏览器组接口 | 建议输入 | 建议返回与处理 |
| --- | --- | --- |
| `POST /api/v1/sessions` | `run_id`、`start_url`，以及约定的项目、视口、超时和可选 Profile 配置 | HTTP 202，`{"session_id":"session_001","status":"starting","poll_after_ms":500}`。任务模块按返回的间隔查会话。 |
| `GET /api/v1/sessions/{id}` | 会话编号 | `starting/running/stopped/failed`。可预览时提供 `preview_url`，失败时提供 `status_reason`。任务层将可预览的 `running` 映射为公开会话的 `ready`。 |
| `POST /api/v1/sessions/{id}/observe` | `run_id`、`step_no`，与同次运行的 `/act` 共用步号序列 | 返回页面 URL、标题和观察结果。启用执行记录时，独立观察记为 `observe` 步骤，成功时 `observation` 保存页面标题。动作内部读取页面不额外占用步号。 |
| `POST /api/v1/sessions/{id}/act` | `run_id`、`step_no` 和动作对象 | 动作结果、变化、可选新观察及产物引用。动作执行失败仍可返回 HTTP 200 与 `status: "failed"`，会话不存在等请求错误按 HTTP 状态处理。 |
| `PATCH /api/v1/sessions/{id}` | 会话编号及停止操作，具体请求体待确认 | 停止会话或返回失败原因。由会话生命周期负责人处理。 |

点击请求示例：

```json
{"run_id":"run_001","step_no":2,"action":{"type":"click","element_id":"details"}}
```

成功动作可返回 `{"run_id":"run_001","session_id":"session_001","step_no":2,"status":"ok","change":"changed","title":"销售概览"}`。失败示例为同一运行和步号，`status: "failed"`，`error: {"code":"ACTION_TIMEOUT","message":"点击超时","retryable":true}`。动作名拟用浏览器稿的 `open/click/type`，Agent 现有的 `navigate/input` 由适配层映射。上述错误码及重试条件待确认。

## 4. React ↔ 浏览器预览

浏览器组草案提供 `GET /api/v1/sessions/{id}/live` 的 WebSocket 升级入口。React 使用后端返回的连接地址打开画面。首轮拟由任务详情返回该地址，独立会话页可从会话详情取得。

连接后先收到 `attached` 文本消息，含 `session_id`、`url`、`title`、`viewport` 和 `seq`。预览组件先核对会话编号，再处理 16 字节帧头加 JPEG 的二进制帧。切页时按浏览器稿的 `page` 事件更新画面。最终帧协议、鉴权、有效期和重连方式由阮永斌提供真实样例确认。断线时显示预览断开，会话可用时重新获取连接信息再连接。

## 5. Agent → 步骤记录、产物与评测

**步骤登记**由 Go 服务在浏览器动作返回后自动完成。Agent 使用已创建的运行编号调用会话动作接口，按运行编号和步号去重。重复步号、跨会话或终态后再次执行返回 409，避免重复点击。以下是统一事件样例。

```json
{
  "run_id": "run_001",
  "session_id": "session_001",
  "step_no": 2,
  "occurred_at": "2026-12-06T10:00:12Z",
  "action": "click",
  "element_id": "204",
  "change": "navigated",
  "target": "查看详情",
  "status": "succeeded",
  "observation": "标题变为销售概览"
}
```

失败事件样例：

```json
{
  "run_id": "run_001",
  "session_id": "session_001",
  "step_no": 2,
  "occurred_at": "2026-12-06T10:00:12Z",
  "action": "click",
  "element_id": "204",
  "change": "",
  "target": "查看详情",
  "status": "failed",
  "error": {
    "code": "ACTION_TIMEOUT",
    "message": "点击超时",
    "retryable": true
  }
}
```

浏览器回执的 `ok` 转为 `succeeded`，`failed` 保留 error 中的 code、message 和 retryable。成功时 change 取 navigated、changed、no_change 三值之一，失败时为空串。element_id 原样透传。登记成功回运行编号和步号。动作成功与评测通过分别记录。

**产物登记**由阮永斌提供已可读取的文件引用，王子毅按运行归档。source_ref 必须是可直接 GET 的地址，且与会话生命周期无关。会话关闭或超时回收后仍须可访问，产物存放在独立路径，会话销毁后仍保留。输入建议包含 `run_id`、`session_id`、`kind`、`name`、`source_ref`，可定位时附 `step_no`，录像附 `recording_started_at`。成功返回 `{"run_id":"run_001","artifact_id":"artifact_001"}`，文件不可读或归属不明时返回登记错误。

**回放与下载**通过 `GET /api/runs/{runId}/artifacts` 查询截图和下载文件，按 `source_ref` 读取。内置失败截图由服务保存，其他文件由提供方保证可读。已登记录像时，通过 `GET /api/runs/{runId}/replay?step_no=2` 获取录像引用及相对起点的毫秒偏移。

**评测**由王子毅调用任务执行入口，输入用例、目标、测试页入口和预期结果，记录实际结果、判定、运行编号及证据。批量评测对前端开放与否、接口路径和用例范围随 MVP 一起确认。Profile、参数化工作流及人工审批另按已确认范围补契约。

## 6. 评审与验收

1. 先确认会话创建方、详情的启动中／就绪／失败样例和 WebSocket 连接样例。验收从 React 创建任务后进入同一次详情，并看到真实会话画面。
2. 再确认动作字段映射、一次成功和一次失败的步骤记录。用真实 Agent 读取「销售概览」，失败时能按运行编号与步号定位原因。
3. 暂停、恢复、接管及回放按范围验收。合入前由接口提供方与调用方共同核对样例，变更字段时在同一 PR 更新契约。

依据 [按模块交接汇总](一期预调研汇总-按模块交接.md)、[后端联调方案](Agent开发与联调方案.pdf)、[浏览器预调研](浏览器操作与会话预调研.md)、[Agent 调研](Agent%20Execute调研报告.zip)和[评测预调研](录制、产物与评测预调研.md)。
