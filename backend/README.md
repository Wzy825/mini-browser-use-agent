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

以浏览器 Session 为例，开始实现时在 `internal/session/` 建包，在包内编写会话逻辑、HTTP 处理函数和相应测试。在 `internal/server/router.go` 注册新路由，把请求交给该包。需要在所有请求之间共享的对象（例如会话管理器），启动时创建一次并交给处理函数。其他模块按同样的方式接入。

组内先约定每个接口的方法、路径、请求字段、成功和失败响应，再各自在模块里开发。任务执行模块可以用 Session 模块提供的操作取得浏览器连接。

## 运行检查

在 `backend` 目录执行。

```powershell
go test ./...
go vet ./...
go build ./...
```
