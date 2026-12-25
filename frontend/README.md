# Mini Browser Use Agent 前端

从首页选择案例，或在任务列表新建任务。提交后，详情页按运行编号查询进度。会话就绪且详情返回预览地址时，页面会自动连接实时画面。

## 快速启动

使用 Node.js 22.12 或更高版本及 npm。以下命令适用于 Git Bash，从仓库根目录执行。

```bash
cd frontend
npm ci
npm run dev
```

首次安装或切换分支后依赖锁文件有变化时执行 `npm ci`。日常开发只需在 `frontend/` 下执行 `npm run dev`。打开终端显示的地址，通常是 [http://localhost:5173](http://localhost:5173)。按 `Ctrl+C` 停止服务。

默认开发配置使用 Mock，无需启动后端。首次体验可打开 [商品比价样例](http://localhost:5173/runs/demo_price)，点击「暂停」，等待详情刷新后再点击「恢复」。刷新页面后，本地修改仍应保留。

| 页面 | 路由 | 用途 |
| --- | --- | --- |
| 首页 | `/` | 选择案例、新建任务、查看最近一次运行 |
| 任务列表 | `/runs` | 查询历史任务、按状态筛选、分页、刷新和新建任务 |
| 任务详情 | `/runs/:runId` | 查看状态、执行步骤和浏览器预览 |
| 浏览器 | `/browsers` | 独立创建、预览和停止真实会话 |
| 测评中心 | `/evaluation` | 按运行编号查询测评结果、执行时间线、执行产物和回放位置 |

### 独立联调真实浏览器

启动 Go API 及其依赖，确保本机可启动 Chrome。修改 Vite 代理后需重启开发服务器。
打开「浏览器」→「创建浏览器」，输入 `https://example.com` 并创建。此页始终访问真实会话接口，任务 Mock 开关不影响它。
首次创建后自动打开预览。关闭弹窗只断开预览，点击「连接」可重新打开，测试完成后点击「停止」释放浏览器。

当前没有全量会话列表接口，只列出当前标签页创建的记录，刷新后保留。Go 回收会话后可能返回 404。
会话请求使用 `/api/v1/sessions`，Vite 保留完整路径。独立预览成功后仍需验证任务详情是否返回同一任务的真实会话。

## 切换到真实接口

团队共享的 [开发配置](.env.development) 保持 `VITE_USE_MOCK=true`。个人联调时，在 `frontend/` 下新建或编辑 `.env.development.local`，写入以下内容并重启 Vite。

```dotenv
VITE_USE_MOCK=false
```

要恢复 Mock，将本地值改为 `true` 或删除这一行，再重启 Vite。`*.local` 已被 Git 忽略。模型密钥只放在后端，前端的 `VITE_*` 变量会暴露给浏览器。

| 功能 | Mock 模式 | 真实接口模式 |
| --- | --- | --- |
| 任务列表与首页最近运行 | 预设样例和本地任务 | 通过 `GET /runs` 查询 Go 后端保存的任务 |
| 创建与详情 | 读写当前站点的 localStorage | 请求 Go API |
| 暂停与恢复 | 本地模拟状态变化 | 请求操作接口，当前 Go 路由尚未注册 |
| 浏览器预览 | 可手动切换预览样例 | 选择「当前任务」并使用详情返回的会话 |

首页和任务列表通过 `useGetRunsQuery` 共享缓存。创建成功后，RTK Query 会让 `RunList` 缓存失效。返回首页时会重新查询，任务列表也可点击刷新按钮手动更新。测评中心始终请求真实接口，请使用同一后端生成的运行编号。

### 验证创建和查询

1. 确认 RabbitMQ、Go API 和 Python Worker 已启动。Go 使用正常启动入口 `go run ./cmd/api`，`-demo` 仅提供只读演示。参见 [后端说明](../backend/README.md)。
2. 访问 [Go 健康检查](http://127.0.0.1:8080/health) 和 [通过 Vite 的健康检查](http://localhost:5173/api/health)。两处均应返回 `{"status":"ok"}`。这一步只验证 HTTP 通信。
3. 打开开发者工具的 Network → Fetch/XHR。新建任务，填写任务目标和可访问的测试页地址。检查请求体包含 `goal` 和 `startUrl`。填写「预期页面标题」时额外发送 `expectedTitle`，留空或只输入空格时省略。Profile、输出格式、运行时限及两个开关目前只供 Mock 保存。
4. 核对创建响应的 `runId` 与详情页地址、后续查询编号一致。刷新页面应重新查询同一任务。任务启动中、运行中或已暂停时约每 2 秒轮询一次，完成、失败或离开页面后停止。
5. 返回任务列表，检查 `GET /api/runs` 响应中的 `total` 和 `items`。后端按创建时间倒序返回全部任务，前端按状态筛选后每页展示 10 条。点击「查看」核对运行编号，再回首页检查「最近运行」。工作流、发起人和时长缺失时显示「—」。
6. 记录运行编号、状态、步骤和错误信息。成功创建任务只说明请求已受理，真实浏览器画面需单独验证。

### 验证标题测评

1. 在真实模式新建任务。任务目标填「获取当前页面标题」，测试页地址填 `https://example.com`，预期页面标题填 `Example Domain`。
2. 等任务执行结束，在详情页点击「查看本次测评」，或在「测评中心」输入同一个 `runId` 并点击「查询」。
3. 对比预期标题 `expected` 和实际标题 `actual`。实际标题取自按步号排序的最后一次成功观察或动作回执。可在「执行时间线」核对步骤，点击「定位回放」查询该步对应的回放位置。

| 测评响应 | 含义与处理 |
| --- | --- |
| 200，`passed: true` | 任务成功且标题一致。 |
| 200，`passed: false` | 标题不一致或任务执行失败。可将预期标题改成其他文字，重新创建任务验证。 |
| 409，`EVALUATION_UNAVAILABLE` | 查看页面显示的后端提示。任务尚未成功或失败时稍后重查；创建时未设置预期标题需新建测评任务；成功运行缺少实际标题时检查执行时间线。 |

后端[开启失败截图](../backend/README.md#保存失败截图)后，若失败步骤已归档内置截图，可在「执行产物」点击「查看截图」。若测评结果关联了该失败步骤，也可从「失败现场」打开同一张图。截图在新标签页打开，会话结束后仍可查看。

### 开发代理与接口路径

Axios 使用 `/api` 前缀。[Vite 开发代理](vite.config.js) 将请求转发到 `http://127.0.0.1:8080`。普通任务接口移除该前缀，测评中心和浏览器会话接口保留完整路径。字段及响应样例见[接口约定](../docs/api-contract.md)。

| 浏览器发出的请求 | Go 收到的请求 |
| --- | --- |
| `POST /api/runs` | `POST /runs` |
| `GET /api/runs` | `GET /runs` |
| `GET /api/runs/:runId` | `GET /runs/:runId` |
| `POST /api/runs/:runId/actions` | `POST /runs/:runId/actions`（尚未注册） |
| `GET /api/runs/:runId/evaluation` | `GET /api/runs/:runId/evaluation` |
| `GET /api/runs/:runId/timeline` | `GET /api/runs/:runId/timeline` |
| `GET /api/runs/:runId/artifacts` | `GET /api/runs/:runId/artifacts` |
| `GET /api/runs/:runId/artifacts/screenshots/2` | `GET /api/runs/:runId/artifacts/screenshots/2` |
| `GET /api/runs/:runId/replay?step_no=1` | `GET /api/runs/:runId/replay?step_no=1`（用实际步号替换 1） |

## 单独验证浏览器预览

保持 Vite 运行。在另一个 Git Bash 终端从仓库根目录执行以下命令，需要 Go 环境。

```bash
cd backend
go run ./cmd/fakeframe
```

在 Mock 模式打开任务详情，将「联调样例」切换为「会话就绪」。组件会连接 `ws://127.0.0.1:8099/ws`。看到画面持续变化后，在模拟服务终端按 `Ctrl+C`，检查页面是否显示断线提示。还可以选择「启动中」和「启动失败」检查对应界面。

**模拟画面只用于验证预览组件。** 验收真实任务时选择「当前任务」，检查详情的 `session.status` 为 `ready`，且包含 `sessionId` 和 `previewUrl`。组件直接连接该地址。在 Network → WS 中检查首条 `attached` 消息的 `session_id` 是否匹配，再确认收到二进制帧，且画面随同一会话的实际操作变化。

## 常见问题

| 现象 | 优先检查 |
| --- | --- |
| 提交后没有 HTTP 请求 | 检查表单校验、Mock 开关及 Vite 是否已重启 |
| `/api/health` 返回 502 | 先直连 Go 的 `/health`，再核对代理端口和 Go 启动日志 |
| 查询返回 404 | 查看错误正文，区分路由未注册和任务编号不存在 |
| 一直显示启动中 | 新建的 Mock 任务默认停在 `pending`。真实模式下按运行编号检查 Go、RabbitMQ 和 Worker 日志 |
| 详情有数据但没有画面 | 检查会话是否就绪、预览地址能否访问、会话编号是否匹配 |

## 代码导航

前端使用 React、React Router、Ant Design 和 Lucide React。修改任务请求时，可以按下面的顺序查找代码。

| 位置 | 职责 |
| --- | --- |
| [main.jsx](src/main.jsx)、[App.jsx](src/App.jsx) | Redux、全局主题、页面布局和路由 |
| [pages/](src/pages/) | 首页、任务列表与创建表单、详情页及轮询 |
| [components/](src/components/) | 案例缩略图和 WebSocket 预览组件 |
| [api/runsApi.js](src/api/runsApi.js)、[store/](src/store/) | RTK Query 接口、请求状态和缓存 |
| [api/evaluation.js](src/api/evaluation.js)、[pages/EvaluationPage.jsx](src/pages/EvaluationPage.jsx) | 测评查询、错误提示和按步号定位回放 |
| [services/runs.js](src/services/runs.js) | 按环境配置选择数据源 |
| [api/http.js](src/api/http.js)、[api/runs.js](src/api/runs.js) | Axios 实例与 HTTP 请求 |
| [mocks/](src/mocks/) | 案例、任务样例和本地存储 |

## 检查与构建

在 `frontend/` 下运行 `npm run lint` 检查代码，运行 `npm run build` 生成 `dist/`，再用 `npm run preview` 本地预览构建结果。

`.env.development.local` 只影响开发模式。默认生产构建未设置 `VITE_USE_MOCK` 时会走真实接口。部署时需为 `/api/` 配置转发，并让直接访问 `/runs/:runId` 的页面请求回退到 `index.html`。
