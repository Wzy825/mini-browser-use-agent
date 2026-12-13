# Mini Browser Use Agent 后端

第一版使用一个 Go 模块和一个 HTTP 服务。团队共用启动入口，各自维护业务包。需要 Go 1.22 或更高版本。

## 本地启动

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

## 读代码的顺序

1. `cmd/api/main.go` 读取监听地址，组装并启动 HTTP 服务。
2. `internal/server/router.go` 注册路由。收到 `GET /health` 时，处理函数写回 JSON。
3. `internal/server/router_test.go` 使用同一个路由处理测试请求，无需先启动进程。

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
