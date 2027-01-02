# Mini Browser Use Agent 一期接口方案 v0.3

在 v0.2 基础上补充任务控制、审批、键鼠接管、Profile、工作流和评测接口。以下路径为 Go 服务路径。已注册的接口与端到端验收结果分开记录。

## 1. 入口与标识

React 任务详情页 `/runs/:runId` 和浏览器管理页 `/browsers` 共用 `BrowserPreview`。Vite 将 `/api/runs` 下的普通任务请求和 `/api/workflows` 去掉 `/api` 前缀。浏览器、Profile、评测及产物请求保留 `/api`。

任务模块生成 `runId`，浏览器模块生成 `sessionId`。由任务模块维护运行与会话的关联。同一会话可以关联不同时段的运行，步骤和产物必须按运行归档。对前端的 JSON 暂用 camelCase，浏览器及评测内部暂用 snake_case，由任务 HTTP 层转换。时间采用 UTC RFC 3339，时长用毫秒。

首轮用例是在团队受控测试页点击「查看详情」并读取标题。预期「销售概览」由评测用例保存。首轮先验收真实预览，再验收 Agent 结果和失败记录。

## 2. React ↔ Agent 任务

### 创建任务

`POST /runs`，由罗权负责。请求示例：

```json
{"goal":"点击查看详情并读取标题","startUrl":"https://example.test/demo","expectedTitle":"销售概览","confirmSensitive":false}
```

仅 `goal` 必填。省略 `startUrl` 时由 Planner 选择起始站点。`expectedTitle` 用于标题评测，`profileId` 指浏览器登录态配置，均可省略。上例地址为占位符。成功返回 HTTP 202 和 `{"runId":"run_001","status":"pending"}`，目标为空或提供的地址无效时返回 400。

**所有点击前都需确认** 对应布尔字段 `confirmSensitive`，默认 `false`。开启后，Agent 每次点击前都请求审批。关闭后，仍对元素名称去除首尾空格、忽略大小写后精确匹配以下名单的点击请求审批。

`submit`、`提交`、`确认提交`、`delete`、`删除`、`pay`、`支付`、`send`、`发送`。

此规则仅针对 Agent 点击。输出格式、任务时限、录像开关暂不随创建请求提交。

### 任务列表与删除

- `GET /runs` 返回 `{total, items}`。
- `DELETE /runs/{runId}` 成功返回 204，无响应体。删除会移除列表记录并提交取消消息，不能据此判断 Worker 已停止。需要保留历史记录时使用 `stop`。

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

`GET /runs/{runId}` 查到任务返回 HTTP 200，找不到返回 HTTP 404 和 `{"error":"run not found"}`。请求失败由 HTTP 状态表示，任务执行失败由响应体里的任务状态表示。

| 情形 | 响应要点 | 页面表现 |
| --- | --- | --- |
| 启动中 | `status: "pending"`，`session: null` 或会话仍处于 `starting`，`steps: []` | 显示启动中，继续查同一个运行。 |
| 会话就绪 | `session.status: "ready"`，含 `sessionId` 与 `previewUrl` | 预览组件建立连接。任务是否运行由顶层 `status` 决定。 |
| 启动失败 | `status: "failed"`，错误包含 `BROWSER_START_TIMEOUT` 等代码及用户提示。若已分配会话，可保留会话编号并标失败。 | 显示失败原因，停止等待预览。 |
| 任务结束 | 都会提供result和step，result当中还会包括这finalanser给用户一个结果 | 展示结果或失败细节。 |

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

`steps` 无数据时返回空数组，首轮每次返回已记录步骤，按步号升序。同一运行内步号稳定。示例终态结果为 `"result":{"title":"销售概览" "finalAnser":"用户需要的结果"}`。前端首轮拟每 1 秒查询一次，避免请求重叠，切换页面或任务结束时停止。刷新时从 URL 读取原运行编号重新查询。预览断线后仍可查询任务状态。

### 任务控制与审批

`POST /runs/{runId}/actions` 请求示例为 `{"action":"pause"}`。通过原运行编号查询后续状态。

| 操作 | 允许的状态与条件 | 生效后 |
| --- | --- | --- |
| `pause` | 运行中，Agent 持有控制权 | `paused` |
| `resume` | 已暂停，控制权未交给用户 | `running` |
| `stop` | pending、running、paused 或有等待原因的 blocked | canceled，保留记录 |
| `takeover` | running、普通 paused 或 blocked 且 waitReason=human | paused 且 waitReason=takeover，仍须申请 WS 租约 |
| `release` | paused 且 waitReason=takeover，前端先归还 WS 租约 | Agent 恢复执行 |

详情中的 `waitReason`、`pendingAction`、`approval` 无值时为 null。可选字段包括 `workflowId`、`profileId`、`controlError`。详情还返回 `confirmSensitive`、`controlOwner`（agent、human、none）和 `canControl`。等待中的 blocked（human 或 approval）继续轮询。最终受阻、succeeded、failed、canceled 停止轮询。

待审批时为 `blocked` 且 `waitReason=approval`。从 `approval` 读取 `approvalId`、`action`、`description`、`status`。向 `POST /runs/{runId}/approvals/{approvalId}` 提交 `{"decision":"approve"}` 或 `{"decision":"reject","reason":"请改用其他操作"}`。驳回后由 Agent 重新规划。

控制与审批均异步受理。202 示例为 `{"runId":"run_001","requestId":"msg_001","action":"pause","accepted":true,"status":"accepted"}`。等待期间禁用重复操作，以详情确认结果。异步失败读取 `controlError.requestId` 和 `controlError.reason`。参数错误返回 400，任务不存在返回 404，状态或决策冲突返回 409 `INVALID_RUN_STATE`。

### 参数化工作流

| Go 接口 | 输入与返回 |
| --- | --- |
| `GET /workflows` | 200，返回 `{items,total}`，一期内置 `page-title` |
| `GET /workflows/{workflowId}` | 200，返回 workflowId、name、parameters，参数含 name、type、default、required |
| `POST /workflows/{workflowId}/runs` | 提交 `{"parameters":{"startUrl":"https://example.com","expectedTitle":"Example Domain"}}`，202 返回新的 runId、status |
| `GET /workflows/{workflowId}/runs` | 200，返回 `{items,total}`，每项含 runId、status、createdAt、parameters |

`page-title` 由模板生成目标，必须提供 `parameters.startUrl`，预期标题可省略。每次换参重跑保留历史。参数错误返回 400，模板不存在返回 404。

## 3. Agent ↔ 浏览器操作与会话

罗权通过下列浏览器组草案申请会话并执行动作。任务流程中的会话由任务模块申请，独立浏览器页可通过公开的会话接口管理会话。Python AgentExecute 和 Go 之间的调用方式待后端确认。

| 浏览器组接口 | 建议输入 | 建议返回与处理 |
| --- | --- | --- |
| `POST /api/v1/sessions` | 会话配置，可选 `profile_id` | HTTP 202，返回实际状态，例如 `{"session_id":"session_001","status":"running","poll_after_ms":0}` |
| `GET /api/v1/sessions/{id}` | 会话编号 | `starting/running/stopping/stopped/failed`。`stopping` 表示主动停止的收尾阶段（不再接受新操作，完成后变为 `stopped`，随后查询返回 404）（`stopping` 为后续约定，当前实现尚未支持；停止期间查询仍返回 404）。可预览时提供 `preview_url`，失败时提供 `status_reason`。任务层将可预览的 `running` 映射为公开会话的 `ready`。 |
| `POST /api/v1/sessions/{id}/observe` | `run_id`、`step_no`，与同次运行的 `/act` 共用步号序列 | 返回页面 URL、标题和观察结果。启用执行记录时，独立观察记为 `observe` 步骤，成功时 `observation` 保存页面标题。动作内部读取页面不额外占用步号。 |
| `POST /api/v1/sessions/{id}/act` | `run_id`、`step_no` 和动作对象 | 动作结果、变化、可选新观察及产物引用。动作执行失败仍可返回 HTTP 200 与 `status: "failed"`，会话不存在等请求错误按 HTTP 状态处理。 |
| `PATCH /api/v1/sessions/{id}` | `{"action":"stop"}` | 停止浏览器会话，与停止任务分开处理 |
| `GET /api/v1/sessions/{id}/tabs` | 无 | 返回当前会话的标签页：`{"session_id","active_tab_id","tab_count","tabs":[{"tab_id","url","title","active","popup","opener_tab_id"}]}`；单会话最多 10 个 tab，超限 `tab_limit_exceeded`。 |
| `POST /runs/{runId}/sessions/{sessionId}/heartbeat` | Worker 为当前任务绑定的会话续期 | 200 返回 `{"active":true}`，无有效绑定返回 409，会话不可用返回 404 |

点击请求示例：

```json
{"run_id":"run_001","step_no":2,"action":{"type":"click","element_id":"details"}}
```

成功动作可返回 `{"run_id":"run_001","session_id":"session_001","step_no":2,"status":"ok","change":"changed","title":"销售概览"}`。失败示例为同一运行和步号，`status: "failed"`，`error: {"code":"ACTION_TIMEOUT","message":"点击超时","retryable":true}`。动作名拟用浏览器稿的 `open/click/type`，Agent 现有的 `navigate/input` 由适配层映射。上述错误码及重试条件待确认。切换标签页使用 `{"action":{"type":"focus_tab","tab_id":"t2"}}`，切换后旧标签页的元素编号失效，需重新 observe。

### 浏览器 Profile

任务用 `profileId`，直接创建会话用 `profile_id`。同一 Profile 不能同时用于两个会话，跨会话复用前先停止旧会话。

| 接口 | 请求与成功响应 |
| --- | --- |
| `GET /api/v1/profiles` | 200，返回 `{"profiles":[]}` 形式的列表 |
| `POST /api/v1/profiles` | 提交 `{"name":"测试账号"}`，201 返回 Profile |
| `GET /api/v1/profiles/{id}` | 200 返回 Profile |
| `PATCH /api/v1/profiles/{id}` | 提交 `{"name":"新名称"}`，200 返回 profile_id、name、updated_at、renamed |
| `DELETE /api/v1/profiles/{id}` | 200 软删除，返回 deleted_at、restorable_until 等字段 |
| `POST /api/v1/profiles/{id}/restore` | 在恢复期内还原，200 返回 Profile |

Profile 包含 `profile_id`、`name`、`project_id`、`status`、`created_at`、`updated_at`，可选 `sites`、`last_used_at`、`deleted_at`。状态为 valid、expired 或 unknown。名称无效返回 400，找不到返回 404，使用中冲突返回 409。

## 4. React ↔ 浏览器预览与人工输入

通过任务详情的 `session.previewUrl` 或会话详情的 `preview_url` 连接 WebSocket `/api/v1/sessions/{id}/live`。核对首条 `attached` 消息中的 `session_id` 后，解析 16 字节帧头及其后的 JPEG。预览连接成功仅表示可以观看。

### 接管与归还顺序

1. HTTP 提交 `takeover`。轮询确认 `status=paused`、`waitReason=takeover`、`controlOwner=human`、`pendingAction=null`、`canControl=true`。
2. 在当前 WS 发送 `{"type":"control","action":"takeover","user_id":"u1"}`。只有该连接收到 `{"type":"control","action":"taken","holder":"human:u1","conn":"c_123"}` 才开放输入。
3. 失焦时发送 `{"type":"input","action":"reset"}` 释放按键，保留租约。归还时先停止输入并重置按键，发送 `{"type":"control","action":"release"}`，收到 `released` 且 `holder=agent` 后再提交 HTTP `release`。
4. 断线清理旧连接租约，不自动恢复 Agent。重连后重新核对任务状态并申请租约。任务层的 `canControl` 仅表示允许申请，不能证明当前连接已获授权。服务端跨模块校验仍待联调。

### WS 输入消息

| type | 字段及约定 |
| --- | --- |
| mouse | action 为 move、down、up。x、y 按实际画面归一化到 0～1。button 为 left、right、middle，buttons 位掩码对应 1、2、4 |
| wheel | x、y 同上，deltaX、deltaY 为滚动量，modifiers 为修饰键 |
| keyboard | action 为 down 或 up，附 key、code、modifiers |
| text | text 为已提交的文本 |

`modifiers` 按位组合 alt=1、ctrl=2、meta=4、shift=8。可携带 `seq` 关联错误。收到 `input_error` 或 `control_error` 时读取 code、message，权限失效时停止发送。
开启鉴权后：HTTP 请求带 `Authorization: Bearer <token>`；WebSocket 与文件/录像链接可用 `?token=<token>`（或登录后下发的 `mba_token` cookie）。`preview_url` 由服务端自动带上 token。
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

**评测概览**使用 `GET /api/evaluations` 查询运行历史。执行成功率为 `succeeded / finished`，评测通过率为 `passed / evaluated`。分母为零显示「—」。`average_ms` 仅统计有耗时的已结束任务，无数据时为 null。失败分类见 `categories`，明细见 `items`。批量发起仍使用命令行，当前没有独立批次详情及成本查询接口。

**回放与文件**使用已登记资源。回放接口返回 `offset_ms`，评测证据中对应 `recording_offset_ms`。失败截图可独立读取，真实录像播放、定位精度和下载文件在会话结束后的可访问性需用实际资源验收。

## 6. 评审与验收

1. 先确认会话创建方、详情的启动中／就绪／失败样例和 WebSocket 连接样例。验收从 React 创建任务后进入同一次详情，并看到真实会话画面。
2. 再确认动作字段映射、一次成功和一次失败的步骤记录。用真实 Agent 读取「销售概览」，失败时能按运行编号与步号定位原因。
3. 暂停、恢复、接管及回放按范围验收。合入前由接口提供方与调用方共同核对样例，变更字段时在同一 PR 更新契约。

依据 [按模块交接汇总](一期预调研汇总-按模块交接.md)、[后端联调方案](Agent开发与联调方案.pdf)、[浏览器预调研](浏览器操作与会话预调研.md)、[Agent 调研](Agent%20Execute调研报告.zip)和[评测预调研](录制、产物与评测预调研.md)。
