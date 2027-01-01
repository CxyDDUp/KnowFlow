# KnowFlow

Go 知识分享社区。当前 API 支持健康检查、用户名查询与注册。[接口与错误响应](api/openapi.yaml)

## 本地启动

使用 go.mod 指定的 Go 工具链。内存模式退出后清空。

```sh
go run ./cmd/api -demo-user alice
curl 'http://127.0.0.1:8080/api/v1/usernames/availability?username=alice'
```

## 配置与退出

| 环境变量 | 默认值 | 含义 |
| --- | --- | --- |
| KNOWFLOW_HTTP_ADDR | 127.0.0.1:8080 | 监听 IP 和端口 |
| KNOWFLOW_READ_HEADER_TIMEOUT | 3s | 请求头读取上限 |
| KNOWFLOW_READ_TIMEOUT | 5s | 整个请求读取上限 |
| KNOWFLOW_WRITE_TIMEOUT | 5s | 响应写入上限 |
| KNOWFLOW_IDLE_TIMEOUT | 60s | 空闲连接上限 |
| KNOWFLOW_DRAIN_DELAY | 0s | 拒绝新业务到关闭监听之间的缓冲期 |
| KNOWFLOW_SHUTDOWN_TIMEOUT | 10s | 关闭监听后等待在途请求的上限 |

收到 SIGINT 或 SIGTERM 时，缓冲期内存活检查仍返回 200，就绪检查与新业务返回 503。默认直接关闭监听。已进入业务的请求继续执行，超时后强制关闭并以非零状态退出。

## 验证

```sh
go vet ./...
go test -race -count=1 ./...
go build -o bin/api ./cmd/api
python3 scripts/smoke.py bin/api
```

M05 复盘见 [Issue #11](https://github.com/CxyDDUp/KnowFlow/issues/11)。入口先绑定端口再报告启动成功。退出信号只控制接收新请求，不能用它提前取消已经开始的注册。测试覆盖监听失败、并发切换、正常结束和超时强关。
