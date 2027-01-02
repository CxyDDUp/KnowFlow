# KnowFlow

KnowFlow 是一个支持版本化写作、互动、中文检索和带出处问答的知识分享社区。Go API 与异步 Worker 独立运行，Web 使用 React 和 TypeScript。当前为未发布候选，真实模型和 OSS 验收仍待授权。

[演示视频](docs/demo.mp4) · [架构、ER 图与事件格式](docs/architecture.md) · [OpenAPI](api/openapi.yaml) · [模块复盘与提交](docs/modules.md) · [版本变更](CHANGELOG.md)

## 运行 Web 演示

在仓库根目录使用 Docker、Compose v2、OpenSSL 和 Python 3。首次运行需要联网获取镜像与构建依赖。

```sh
./deploy/start.sh base
python3 deploy/demo.py
python3 deploy/verify.py base
```

打开 [本机演示](https://127.0.0.1:8443)，证书为本地自签。使用林舟、小雨或言之登录，密码保存在本机 .local/demo-password。基础组可发布和互动。停止用 `./deploy/stack.sh base stop`，需要媒体、事件、搜索和监控时按[部署手册](deploy/README.md)启动 full。外部模型默认关闭。

[压测结果](performance/results.md) · [评测说明](evaluation/README.md) · [故障演练](docs/recovery/README.md) · [监控面板](deploy/monitoring/knowflow.json) · [发布检查](docs/release.md)

![KnowFlow 的文章发现页](docs/web/discover-1440.png)

## 仅运行内存演示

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

M06 同名注册直接依靠唯一键仲裁，查名不预留用户名。完整集成测试还需本机 MinIO、Redis 7.4+、OpenSSL、Kafka 与 JDK、MySQL 8.4 的 mysqld、mysql 和 mysqldump，可用 MYSQL_BIN 指定 MySQL 可执行文件目录。脚本只操作自己新建的临时目录，MySQL 通过 Unix socket 访问。

```sh
go build -o bin/ ./cmd/...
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

## M08 文章接口

所有路径相对 /api/v1。除公开读取外需 Bearer 访问令牌。写入携带唯一 operation_id（1–80 字节），重试沿用原参数。409 时保留本地输入并重新读取草稿。每次修改和状态切换递增 revision，只有公开状态变化递增 version。雪花 ID 使用 KNOWFLOW_NODE（默认 0，范围 0–1023），同节点通过 MySQL 分配互斥的逻辑毫秒段。API 账户需要读写 id_slots。

| 请求 | 内容 |
| --- | --- |
| POST /me/articles | 传 operation_id 和 content 对象创建草稿，允许空对象 |
| GET /me/articles | 我的文章，before 为上页末尾 ID，每页最多 20 条 |
| GET 或 PUT /me/articles/{id} | 读取或完整保存草稿。保存需 operation_id、revision 和 content |
| POST /me/preview | 传 markdown，返回过滤后的 html |
| POST /me/articles/{id}/publish | 传 operation_id 和 revision，生成快照与 Outbox 事件 |
| GET /articles/{id} | 只读当前已发布快照，撤回后返回 404 |
| GET /me/articles/{id}/versions | 历史快照列表，before 按版本号分页。追加 /{version} 读取详情 |
| POST /me/articles/{id}/withdraw | 传 operation_id 和 revision 撤回 |
| POST /me/articles/{id}/restore | 另传 source_version，替换草稿并发布为新版本 |
| POST /me/articles/{id}/delete | 先撤回已发布文章，再传 operation_id、revision 和 confirm 为 true |

content 字段为 title、markdown、tags 字符串数组和可选的 cover。发布时标题为 1–120 字，正文非空且至多 1 MiB，标签至多 5 个。渲染使用返回的 html。两个 API 实例的并发发布和 Outbox 回滚测试由 scripts/mysql_test.py 执行。

## M09 私有文件

本地先生成独立的 KNOWFLOW_OBJECT_ACCESS 和 KNOWFLOW_OBJECT_SECRET，后者至少 16 个随机字符。设置 KNOWFLOW_OBJECT_STORE=minio、KNOWFLOW_OBJECT_ENDPOINT=http://127.0.0.1:9000 和 KNOWFLOW_OBJECT_BUCKET=knowflow。先运行 ./deploy/minio.sh 构建本地镜像，再运行 docker compose --profile objects up -d minio，待服务可用后运行 go run ./cmd/media init 创建私有桶，再启动 API。也可使用已安装的 minio server。省略存储配置时文件操作返回 503。

阿里云使用 KNOWFLOW_OBJECT_STORE=oss，另设 KNOWFLOW_OBJECT_REGION 和 HTTPS 地区端点，预建私有桶，限制授权到 stage/ 和 verified/ 前缀。浏览器直传需为 Web 来源配置 PUT 和 Content-Type 的 CORS 权限。生产环境限制临时上传大小与存储配额。签名地址仅短时有效，禁止写入日志或正文。

1. 先创建草稿。向 /api/v1/me/articles/{id}/uploads POST mime、size 字节数和 sha256 十六进制摘要。
2. 5 分钟内向返回的 upload_url PUT 原文件，设置声明的 Content-Type。完成后 POST /api/v1/me/media/{id}/complete。失败时单文件重试，内容有变化时申请新地址。
3. 图片上限 10 MiB、1600 万像素和单边 16384，格式支持 JPEG、PNG 和 WebP。MP4 上限 200 MiB，验证容器边界和视频轨道，不做转码。正文插入 `![图](/api/v1/media/123)` 或 `[视频](/api/v1/media/456)`，封面可填返回的图片 path。单篇至多 100 个托管资源。私有预览从 /api/v1/me/media/{id} 携带访问令牌获取。
4. 定期运行 go run ./cmd/media cleanup。每次复查最多 200 项，清理满 24 小时的暂存对象和无引用文件。版本 0 保护草稿，历史发布版本的引用一直保留至文章确认删除。

## M10 评论

GET /api/v1/articles/{id}/comments 按创建时间和 ID 升序返回 items、可见评论及回复总数 count。每页 20 条，把 next 作为下一页的 after。对同一路径携带访问令牌 POST operation_id、纯文本 body（去空白后 1–2000 字）及可选的 reply_to。回复沿用原 root_id，reply_user 指明被回复用户。返回 201 和评论 ID，重复操作复用结果。

DELETE /api/v1/articles/{id}/comments/{comment} 仅限本人。仍有回复的评论保留已删除占位且不计数。文章撤回时读写均返回 404。创建和删除事件与评论同事务入库，事件只含路由所需的 ID，正文按文章当前状态读取。

## M11 点赞与收藏

默认使用 Kafka。设置 KNOWFLOW_KAFKA_BROKERS（多个地址用逗号分隔），先创建 knowflow.reactions 主题，然后启动 API 和独立的 go run ./cmd/worker。生产环境设置合适的副本数与最小同步副本。仅做同步写基线时可在 API 设置 KNOWFLOW_REACTION_MODE=sync。完整集成测试需要 Kafka 4.x 命令行和 JDK，先运行 go build -o bin/ ./cmd/...。脚本为 Kafka、MySQL、MinIO 和 Redis 创建隔离数据目录，脚本结束时退出这些测试实例。

- PUT /api/v1/me/articles/{id}/reactions/{kind}，kind 为 like 或 favorite。正文携带 active 布尔值和每个用户唯一的 operation_id（1–80 位字母数字、下划线或连字符）。202 响应包含版本与当前处理状态。
- GET /api/v1/me/operations/{operation_id} 查询本人的结果。unconfirmed 表示队列确认未知，503 或超时后先查询再按原操作重试。queued 表示已受理，applied 表示已生效，superseded 表示已被更新版本取代，failed 表示目标已不可用。按关系分配版本，批次内只落地最高有效版本，重复消费不增加计数。
- GET /api/v1/me/articles/{id}/reactions 查询自己的状态及公开计数。访客使用 /api/v1/articles/{id}/reactions。GET /api/v1/me/favorites 读取自己的收藏，以末尾文章 ID 作为 before 翻页。已失效收藏可以取消。

## M12 关注与消息

PUT /api/v1/me/following/{用户 ID} 提交布尔值 active，重复设置返回当前状态。GET /api/v1/users/{id}/followers、/following 和 /articles 查看粉丝、关注和公开文章。GET /api/v1/me/following/articles 查看关注作者的文章。列表按 ID 倒序，使用 before 传上页末尾 ID。

GET /api/v1/me/notifications 返回本人消息 items、总未读 unread 和最新消息 ID through。PUT /api/v1/me/notifications/{id}/read 标记单条。全部已读使用 PUT /api/v1/me/notifications/all/read，在请求体中回传点击时的 through，之后到达的消息不受影响。消息只保存目标 ID，读取时按当前权限补充标题，已撤回目标仅保留失效提示。收藏和自己触发的动作不发消息。

## M13 可靠事件

生产默认通过 MySQL ROW Binlog、Debezium 和 Kafka 投递 Outbox，独立运行 bin/worker -role notifications。仅在本机小规模开发时可在 API 和互动 Worker 同时设置 KNOWFLOW_EVENT_MODE=inline，直接在业务事务内写入消息。详见 [部署、演练与恢复](deploy/connect/README.md)。

## M14 计数和位图

另启 bin/worker -role counts，设置与 API 一致的 KNOWFLOW_REDIS_URL 和 KNOWFLOW_COUNTER_ENCODING（默认 compact，可选 hash）。计数从当前事实刷新，回放旧事件也不会恢复旧关系。Redis 不可用或对应计数不存在时读 MySQL。公开详情可用 X-Visit-ID（至多 80 字节）对同一次打开重试去重，省略时使用每次独立的请求 ID。访问记录在通过版本与公开状态检查后写入，客户端随后中断连接仍可能计数。个人点赞和收藏状态从本人关系接口读取。

compact 使用大端 3 个 uint32 和 1 个 uint64。Redis BITFIELD 对浏览量拆成高低两个 32 位字段，Lua 在进位或借位前验证边界。关系位图按数据库分配的稳定序号每 8192 位分片。Redis 投影不保存正文或授权依据。真实投影用当前事实绝对值覆盖，增减原语单独测试。重放计数时使用 -consumer counts。

### 本机计数微基准

Redis 8.12.2，Unix socket，单客户端顺序写入再读取同一组 1000 条记录，MEMORY USAGE 求和包含键和 Redis 对象开销。复现使用 scripts/mysql_test.py 中的 TestRedis。以下为一次本机记录，不代表端到端性能。

| 编码 | 总字节 | 写操作/秒 | 读操作/秒 | 平均写入 µs | 平均读取 µs |
| --- | ---: | ---: | ---: | ---: | ---: |
| Hash | 101890 | 57299 | 86131 | 17.5 | 11.6 |
| 20 字节 String | 80000 | 82500 | 117819 | 12.1 | 8.5 |

## M15 对账与修复

维护工具与 API 使用相同 MySQL、Redis 和编码配置。默认只检查。定期抽样、单篇修复和全量修复分别执行以下命令，替换示例文章 ID。单篇修复可再指定 -shard 0 限定位图分片。

```sh
bin/reconcile -operator "$USER" -sample 100 -interval 15m
bin/reconcile -operator "$USER" -article 123 -repair
bin/reconcile -operator "$USER" -repair
```

rebuild_runs 记录操作者、范围、起始事件水位、当前文章、进度和结果。counter_diffs 记录版本、预期值、实测值、异常位图键与处置结果。一次只锁定一篇文章，获取锁后重新读取已提交的事实。共享锁的写入在切换后继续，由 counts 消费组刷新后续变化。重建不会发送通知。

工具在同一 Redis 哈希槽旁路写入带过期时间的临时键，核对后用 Lua 一次切换本篇键。临时数据缺失时保持原读路径，重新运行即可。全量重建按文章逐步生效。大集合上单篇校验会增加该文章的写入等待，建议先抽样估计耗时，再选择低峰运行时间。

## M16 首页和关注流

GET /api/v1/feed/latest 和 /api/v1/feed/hot 支持访客。GET /api/v1/me/feed 只展示登录用户当前关注作者的公开文章。每页 20 条，沿用 next 作为下一页 cursor，30 分钟内有效。游标包含初始时间、排序边界和用户范围，后续请求重新校验公开状态和关注关系。刷新从无游标请求开始。热门榜固定首屏时间，以最近 7 天浏览、有效评论和互动净增按 1、3、2 加权，按文章年龄衰减。

运行 bin/worker -role feed。API 和分发 Worker 一致设置 KNOWFLOW_FEED_MODE（pull、push 或默认 hybrid）和 KNOWFLOW_FEED_THRESHOLD（默认 1000）。pull 读时关联当前关注，push 将文章 ID 分发到每位粉丝收件箱，hybrid 对达到阈值的作者改为读时合并。调整阈值时需要重建受影响作者的分发记录。文章 ID 为收件箱唯一键的一部分，撤回和取消关注直接从事实表过滤。

本地无缓存基线使用内联事件模式、两位作者、22 篇相同文章、三条关注关系，混合阈值取 2 以覆盖两条分支。以下为 12 次首屏请求的中位数和一次创建至读取用时。写入量按目标文章分发后留存行数计算，未统计数据库内部写入。三组翻页均取回相同的 22 篇目标文章。1000 是可配置的起点，生产阈值仍需负载测试。

| 方式 | 分发行数 | 首屏 p50 毫秒 | 新文创建至可见毫秒 |
| --- | ---: | ---: | ---: |
| 读扩散 | 0 | 0.640 | 2.318 |
| 写扩散 | 33 | 0.701 | 2.704 |
| 混合 | 11 | 0.662 | 2.734 |

## M17 Feed 缓存

缓存键区分频道、用户、分发模式、阈值和翻页边界。5 秒内同键 4 次访问后启用 Ristretto 进程缓存，上限 8 MiB，最多保存 1 秒。Redis 列表缓存保留文章 ID、版本和分页边界，通常 2–2.5 秒，热点延长 1 秒，空列表缩短到 500 毫秒。公开卡片按 ID 和版本隔离 5–6 分钟。

缓存命中时批量查询当前公开状态及关注关系，再批量读取卡片和计数。任何版本、权限或卡片失配都会重新查列表。发布、恢复、撤回、删除和关注变化使 Redis 列表代次更新，并通知其他进程。Redis 失联时回查 MySQL。singleflight 合并同键请求，最多 16 组同时查询，超过时返回 503。API 停机日志的 feed.cache 记录完整排序查询次数，不含每次读取的授权查询和计数查询。

本机 scripts/feed_test.py 使用 16 路并发读取同一首页共 80 次，随后撤回首篇并逐实例复查。一次运行中单实例完整排序 2 次，双实例分别为 2 次和 0 次。分布受先后顺序影响。断开 Redis 后公开列表仍可读。

## M18 共享限流

Redis 使用服务器时间和 Lua 原子执行令牌桶。按请求来源 IP 与去除首尾空白的用户名组合，登录默认每分钟 10 次，可用 KNOWFLOW_LOGIN_PER_MINUTE 调整至 1–180。另有每 IP 每分钟 180 次登录上限。点赞、收藏、评论和关注共享每用户每分钟 120 次，问答每用户每分钟 10 次。公开读取按 IP 和路由每分钟 600 次。额度用尽返回 429、Retry-After 响应头和 retry_after 秒数。

Redis 断线时登录、刷新和受保护操作返回 503，公开读取使用每进程 30 次/分钟的保守桶，按 IP 与路由隔离。未配置可信代理，按直连地址识别请求来源。部署代理需要明确可信网段。集成测试用独立的两台默认配置实例检查共享额度、身份隔离和恢复，其余批量功能测试使用较高的登录额度。

## M19 中文搜索

配置 KNOWFLOW_ES_URL 与可选的 KNOWFLOW_ES_API_KEY，生产使用有认证的 HTTPS。首次迁移后运行 bin/index 建立 knowflow-articles 别名，再启动 bin/worker -role search。后续重建使用新索引，增量更新在构建期间双写。旧版本通过 external_gte 和撤回标记阻止覆盖，切换别名前刷新新索引。保留旧索引便于核查，运维需要安排磁盘保留策略。

- GET /api/v1/search?q=数据库 支持 tag 筛选和 rank 参数，默认 bm25，另有 hot、boost、decay。标题、标签和正文使用 CJK 分词，依次加权 4、2、1。返回的高亮片段已启用 HTML 编码，前端只应解释 mark 标签。
- GET /api/v1/search/suggest?q=数据库 提供最多 8 条标题前缀匹配。所有结果返回前向 MySQL 复核当前文章版本和公开状态。
- 传 next 作为 cursor 翻页，查询、标签和排序必须保持一致。PIT 与 search_after 位置由服务端保留约 110 秒，过期返回 400，服务异常返回 503。

本机集成测试需设置 ES_HOME 指向解压后的 Elasticsearch 8.19.3，默认 bin/elastic/elasticsearch-8.19.3。执行 go build -o bin/ ./cmd/... 和 KF_TEST_SEARCH=1 python3 scripts/mysql_test.py。脚本使用独立的回环节点与临时配置，不会连接个人搜索集群。

## M20 自动摘要与预索引

设置 KNOWFLOW_ES_URL 后运行 bin/worker -role knowledge。只处理当前公开的发布快照。Markdown 按标题、空行、代码围栏分段，长段按 UTF-8 边界拆分，保留原文字节偏移。Elasticsearch 索引 knowflow-chunks-v1 使用 CJK 和本地 384 维字符一元、二元组特征。向量无需向外部服务发送原文，对深层语义和同义改写的识别能力需要独立测量。

GET /api/v1/articles/{id}/summary 返回当前版本、预索引状态及生成状态。摘要由 [DeepSeek Chat API](https://api-docs.deepseek.com/) 生成，默认 deepseek-flash，可设置 KNOWFLOW_DEEPSEEK_MODEL。只有同时注入 DEEPSEEK_API_KEY 与正整数 KNOWFLOW_AI_DAILY_TOKENS 才允许付费请求。每日 UTC 预算先预留输入字节数、输出上限与请求余量，成功时按实际用量调整。服务报错和不确定结果保留预留量。摘要输出至多 512 tokens，输入过长时标记不可用。测试会移除真实密钥。

生成结果按文章 ID、版本、内容摘要、模型和提示词版本隔离。未启用模型或生成失败时仍可查阅文章，状态 unavailable 的 reason 字段标识原因。不要将摘要模型失败解释为文章无内容。真实模型质量与 HTTP 测试替身的结果分别记录。

## M21 单篇问答

登录后 POST /api/v1/me/articles/{id}/ask，JSON 包含 version、operation_id 和 question（至多 1000 字）。先按文章和当前版本过滤，分别检索 BM25 与余弦向量候选，融合排名后取至多五段，按字节偏移与 MySQL 原文核对。候选段和问题作为不可信输入交给模型。模型未配置、索引尚未就绪和预算耗尽分别返回 503 的 provider_unavailable、index_preparing 和 quota_exhausted。输出上限 1024 tokens。

为避免输出未核对的引用，服务端先收齐模型 JSON 并校验引用编号，再通过 SSE 分段发送 sources、delta 和 done。客户端中止 fetch 可取消未完成请求，缺少 done 时应标记不完整。每段发送前复查文章公开状态和版本。GET /api/v1/me/answers/{id} 只允许本人读取。版本变更返回 409 并标明旧版本，撤回返回 404。引用编号和位置校验不能证明语义正确，引用准确率需要实际评测。

### M22 搜索与问答评测

[固定样本、执行说明与实测数据](evaluation/README.md) 包含 50 条搜索和 100 个问答及权限用例。离线召回与权限检查已运行，真实生成和人工复核单独验收。

### M23 Web 社区

在项目根目录构建 Go 二进制。开发时让 API 监听 127.0.0.1:8080，在本机 HTTP 模式设置 `KNOWFLOW_LOCAL_HTTP=1`。Web 与 API 经同源代理访问，生产环境使用 HTTPS。上传还需允许网页源向对象存储发起带 Content-Type 的 PUT，浏览器必须能直达签名地址。

```sh
cd web
npm ci
npm run build
npm run dev
```

浏览器访问 http://127.0.0.1:5173 。通过 KF_API 指定不同的 API 源地址。访问令牌仅存于内存，使用 HttpOnly Cookie 轮换，支持浏览器 Web Locks 时跨标签页串行刷新。自动保存间隔 10 秒。草稿冲突可查看服务器版本并复制当前输入。正文经服务端 Markdown 渲染和浏览器净化。引用按已发布原文的 UTF-8 字节范围定位，打开时再次校验回答权限。

```sh
(cd web && npx playwright install chromium --only-shell)
go build -o bin/ ./cmd/...
KF_BROWSER=1 KF_TEST_SEARCH=1 python3 scripts/mysql_test.py
```

测试在 1440×940、390×844 下使用两个隔离 Chromium 会话，覆盖注册、登录、两图一视频、失败替换、双击发布、搜索、关注、喜欢与收藏、问答、原文定位、评论通知、修订、撤回和重新发布。使用真实 MySQL、Redis、MinIO、Elasticsearch，互动同步写、通知内联、索引按事件回放。临时构建通过 Go overlay 将模型端点替换成本机固定响应，正式二进制不带此配置。浏览器截图保存在 bin 目录。

### M24 监控和排查

API 和 Worker 默认关闭运维监听。为每个进程分配独立的 `KNOWFLOW_ADMIN_ADDR`（例如 127.0.0.1:9091），设置至少 24 字节的随机 `KNOWFLOW_ADMIN_TOKEN`。在受信网络或隧道内以 Bearer 认证访问 /metrics 和 /debug/pprof/{profile,heap,goroutine,allocs,block,mutex}。禁止将此端口接入公共网关。监控模板位于 [deploy/monitoring](deploy/monitoring)。积压数统计尚无消费回执的事件，包含待处理死信，互动积压包含未确认操作。相同角色多副本观察同一库时取 max。

设置 `OTEL_EXPORTER_OTLP_ENDPOINT` 向内部 OTLP HTTP 收集器导出跟踪。启用跟踪时请求 ID 由 32 位十六进制 Trace ID 与 16 位 Span ID 组成。API 生成 ID，异步消费者从数据库原始事件恢复上游上下文。不要把访问日志中的 ID 放进 Prometheus 标签。

`KF_TEST_SEARCH=1 KF_OBSERVE=1 python3 scripts/mysql_test.py` 验证隔离管理端口、OTLP 导出和阻塞恢复。[演练记录](deploy/monitoring/lock-test.json) 中详情请求从 11.26 ms 增至 1394.52 ms，释放表锁后为 4.91 ms。排查时从 SlowRead 的 route 找访问日志，按请求 ID 前 32 位查 mysql.article.read，采集受保护的 goroutine 快照，核对 article.Store.Read 等待 database/sql 与 MySQL 锁持有者。测试通过独立连接锁表 1.5 秒模拟等待，解锁后重新读取同一篇文章并检查通知消费者 Trace ID。单次故障不足以触发持续一分钟的告警，以上是三个独立观测值。

### M25 故障与恢复

[隔离演练、恢复手册和秒级测量](docs/recovery/README.md) 覆盖数据依赖、消费者、死信、权限和停机。脚本不对运行中的业务环境注入故障。

## M26 性能与缓存

[压测与可见性报告](performance/README.md) 附有每轮原始指标和复现命令。详情缓存命中后仍校验公开状态与版本。单实例 50 虚拟用户对照中，详情 P95 下降、P99 上升。涉及撤回或权限变化时以事实库为准。

## M27 部署与回退

[部署手册](deploy/README.md) 包含六个 Compose 分组、全量实测、独立的 API 与 Worker 部署和双副本升级回退。[迁移与恢复说明](docs/migrations.md) 列出数据库版本与备份校验。全新数据卷上 20 次流程均通过，68 条事件对应 340 条回执，25 篇文章对账差异为零。模型默认关闭，媒体使用本地私有 MinIO。

## M28 自动化与交付

[GitHub Actions](.github/workflows/verify.yml) 在推送和 PR 上运行基础与集成检查。手动勾选 release 追加 CDC 故障复验和长压测。[发布清单](docs/release.md) 区分本地证据、真实外部服务与人工质量复核。普通 CI 不读取模型或云端凭据，也不自动发布。
