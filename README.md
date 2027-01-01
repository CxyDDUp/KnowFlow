# KnowFlow

Go 知识分享社区。当前 API 支持健康检查、账号登录、资料与设备管理。[接口与错误响应](api/openapi.yaml)

## 本地启动

使用 go.mod 指定的 Go 工具链。内存模式退出后清空。

```sh
KNOWFLOW_STORE=memory go run ./cmd/api -demo-user alice
curl 'http://127.0.0.1:8080/api/v1/usernames/availability?username=alice'
```

## MySQL 8.4（默认）

在独立开发环境导出 MYSQL_ROOT_PASSWORD 和 MYSQL_PASSWORD，使用随机字母数字串。不要将实际值提交到 Git。已有 MySQL 可直接设置 KNOWFLOW_MYSQL_DSN，跳过 Compose。迁移与 API 进程分别注入所需权限的账户。

```sh
docker compose up -d --wait mysql redis
mkdir -p .local
test -f .local/signing.pem || (umask 077 && openssl genrsa -out .local/signing.pem 3072)
export KNOWFLOW_JWT_KEY="$PWD/.local/signing.pem"
export KNOWFLOW_REDIS_URL=redis://127.0.0.1:6379/0
export KNOWFLOW_LOCAL_HTTP=1  # 仅回环地址开发使用
export KNOWFLOW_MYSQL_DSN="knowflow:${MYSQL_PASSWORD}@tcp(127.0.0.1:3306)/knowflow"
go run ./cmd/migrate
go run ./cmd/api
```

迁移按文件名顺序运行。新增结构时添加独立的单条 SQL 文件，保留旧文件和哈希。迁移前备份数据库，在隔离库中演练恢复。遇到 dirty 状态时停止发布，核实失败原因，用备份恢复并重新迁移。API 检查版本后才监听，临时连接错误最多尝试 5 次，运行中断线不会切换到内存。演示参数只在显式选择 memory 时支持。

M06 同名注册直接依靠唯一键仲裁，查名不预留用户名。测试需要 redis-server 7.4+、OpenSSL 和本地 MySQL 8.4 的 mysqld 和 mysql，可用 MYSQL_BIN 指定可执行文件目录。脚本只操作自己新建的临时目录，数据库不监听 TCP。

```sh
go build -o bin/api ./cmd/api
go build -o bin/migrate ./cmd/migrate
python3 scripts/mysql_test.py
```

## M07 账号升级

先停掉所有旧版写入实例，备份再迁移。旧用户名、ID 和时间保持原样，无凭据账号保留且无法登录或重新注册。正式环境只运行 MySQL 模式，所有实例挂载同一 RSA 私钥，使用 HTTPS，移除 KNOWFLOW_LOCAL_HTTP。Redis 使用独立的 7.4+ 实例，支持字段过期和 Lua，限制网络和命令权限，生产使用 rediss。会话存储不可用时登录、刷新和受保护请求返回 503。就绪探针继续检查 MySQL，让公开内容仍可读。会话数据丢失后需重新登录。内存模式仅演示 M06 的匿名查名和注册。

旧客户端仅 POST /api/v1/users 提交 {"username":"alice"} 会收到 400 和 {"error":"invalid_password"}。新客户端同时提交 password、confirm_password，密码为 10–128 个 Unicode 码点，区分首尾空白。注册成功后单独登录。资料允许昵称 1–64 字、简介至多 500 字，头像使用 HTTPS URL 或留空。

登录返回 15 分钟访问令牌和 7 天 HttpOnly 刷新 Cookie。访问令牌只存在内存，受保护请求使用 Authorization Bearer。刷新请求携带 X-KnowFlow-Refresh 值 1 和 Cookie，同一浏览器应串行刷新。重复使用旧刷新令牌将撤销此设备。退出当前设备、指定设备或全部设备分别调用 DELETE /api/v1/me/sessions/current、/api/v1/me/sessions/{id} 或 /api/v1/me/sessions。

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
