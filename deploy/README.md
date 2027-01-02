# 本机部署与回退

从仓库根目录执行。使用独立 Docker 开发环境、支持 profiles 与可选 depends_on 的 Compose v2、OpenSSL 与 Python 3。Docker Engine 在本机运行。端口 3306、6379、8443 仅绑定回环地址，媒体和监控另用 9000、3000。请勿将整套开发配置暴露到公网。

## 从空目录启动

```sh
./deploy/start.sh base
python3 deploy/demo.py
python3 deploy/verify.py base
curl --cacert .local/localhost.crt https://127.0.0.1:8443/api/v1/feed/latest
```

启动脚本在 .local 生成随机口令、JWT 私钥、监控凭据与 30 天演示证书。保存好整个目录，切勿提交。首次启动由 MySQL 自动建库，migrate 单独运行，成功退出后启动 API 和 Nginx。可从 https://127.0.0.1:8443 查看，浏览器会提示自签证书。用本地证书核对身份，无需修改系统信任设置。林舟、小雨、言之三个演示账户共用 .local/demo-password 中的随机密码，脚本使用固定操作号创建四篇文章。仅在独立演示库执行。

| 分组 | 新增或启用的服务 | 建议给 Docker 的起始内存 |
| --- | --- | ---: |
| base | MySQL、Redis、迁移、API、Web，同步互动与内联通知 | 2 GiB |
| media | 基础组和私有 MinIO | 2 GiB |
| observe | 基础组和 Prometheus、Grafana | 3 GiB |
| events | 基础服务和 Kafka、Connect、互动、通知、计数、Feed 消费者 | 4 GiB |
| search | 事件组和 Elasticsearch、重建任务、搜索与知识消费者 | 5 GiB |
| full | 同时启用媒体、事件、搜索与监控 | 6 GiB |

建议值用于启动，构建期、实际业务和索引规模另计。所有分组共用 knowflow 项目和命名卷。切换组前按原组名 stop，避免残留的消费者继续投影。不要使用 down -v 或移除卷。

```sh
./deploy/stack.sh base stop
./deploy/start.sh full
python3 deploy/demo.py
python3 deploy/verify.py full --samples 20
./deploy/stack.sh full ps -a
./deploy/stack.sh full stop
```

媒体和全量组首次启动需要本机 Go、curl、tar 和 shasum 构建 MinIO。脚本校验原版源码归档并保留 LICENSE。容器内部使用 minio:9000，浏览器直传地址单独签为 127.0.0.1:9000。跨主机部署要替换 HTTPS 签名端点、Nginx 的 CSP 和对象存储 CORS。OSS 需独立的私有测试桶与权限。

事件组使用三个分区、单副本 Kafka。启动脚本给捕获账户分配权限，向私有 Connect 安装仅捕获 knowflow.outbox 的配置，并等待 RUNNING。若连接器失败，检查 `./deploy/stack.sh events logs --tail 60 connect`，保留位点，修复后执行 `python3 deploy/connect/configure.py events`。搜索与全量组换成实际组名。迁移、建桶、建主题和建索引是一次性任务，退出码 0 正常。索引重建会保留旧索引。切换分组时留意旧事件回补。

知识预索引可离线运行。模型默认关闭。只有获得外部处理与费用授权后才在私有环境设置 KF_AUTHORIZED_MODEL_KEY 和正数 KNOWFLOW_AI_DAILY_TOKENS。启用前确认历史事件是否含需要限制外发的文章。不要将展开后的 Compose 配置或连接器配置贴入日志。

## 构建与诊断

```sh
./deploy/init.sh
for group in base media events search observe full; do ./deploy/stack.sh "$group" config --quiet; done
docker build --target server -t knowflow:m27 .
docker build --target web -t knowflow-web:m27 .
```

服务镜像为无 shell 的 scratch，运行 UID 10001。Web 运行 UID 101。默认标签 m27，可在启动和管理时用相同 KF_TAG 选择镜像。有本地 Go、npm 依赖及基础镜像时，也可以先在 web 目录执行 npm ci，回到根目录执行 ./deploy/offline.sh，然后使用 `./deploy/stack.sh base up -d --no-build --pull never`。事件类分组手动启动后仍需运行 configure.py。

Grafana 位于 http://127.0.0.1:3000，账户 admin，密码见 .local/compose.env 的 GRAFANA_PASSWORD。Prometheus 只在私网访问，observe 抓取 API，full 抓取 API 与六个 Worker。仅在专用 observe 测试环境运行 `python3 deploy/alarm.py`，该脚本会停止 API、等待 ProcessUnavailable 触发并重新启动 API。演练异常中止时用 `./deploy/stack.sh observe start api` 恢复。数据恢复步骤见[迁移手册](../docs/migrations.md)和[故障手册](../docs/recovery/README.md)。

## kind 双副本

使用独立 Docker 实例、支持按平台保存镜像的 Docker CLI、kind、kubectl 和本机 Go、Node。准备本机模块缓存并在 web 安装 npm 依赖。仅使用名为 knowflow 的专用演练集群和 bin/kubeconfig。首次创建前确认没有同名的其他集群。两种版本共享数据库结构。

```sh
docker pull mysql:8.4
docker pull redis:8-alpine
docker pull apache/kafka:4.2.0
./deploy/offline.sh
./deploy/kind/setup.sh
./deploy/kind/candidate.sh
python3 deploy/kind/check.py
KUBECONFIG="$PWD/bin/kubeconfig" kubectl --context kind-knowflow -n knowflow get pods
```

setup 仅导入本机架构的镜像，创建命名空间、ConfigMap、Secret、MySQL PVC、Redis、Kafka、迁移 Job、两个 API 和独立互动 Worker。API 用 HTTP 存活与就绪检查，Worker 用管理端口 TCP 检查，不能据此判断消费是否追平。单节点演练仅 MySQL 使用 PVC，Redis 和 Kafka 未配置持久卷，不能承担生产高可用。通知为内联模式。

check 通过回环端口分别访问两个 Pod，提交并发注册、登录限流、发布、互动、撤回、恢复和撤销会话。随后把 API 从 m27 逐个替换为 m27-candidate，观察旧实例拒绝新业务，再执行 rollout undo 并检验两副本读到同一内容。候选镜像来自相同源代码，含独立构建标记，演练不跨数据库版本。最后只扩缩互动 Worker，重启 MySQL 并重新读取已发布文章。中断时先核对 rollout history，确认上个版本后回滚 API。数据库回退必须另行评估备份与新增写入。

## 本次实测

Apple M4、16 GB、macOS arm64，使用专用 Colima 虚拟机，Docker 可用内存约 4.79 GiB。使用 Go 1.27.3、Node 24、MySQL 8.4、Redis 8、Kafka 4.2.0、Debezium 3.8.0.Final、Elasticsearch 8.19.3、Prometheus 3.5.0、Grafana 12.2.0。普通与离线构建均通过。六组配置均校验并实际启动过。各组分别测量，未与 kind 同时运行。以下为 docker stats 读取的容器用量合计，未包括虚拟机管理开销和构建峰值。

| 场景 | 一次采样 | 确认结果 |
| --- | ---: | --- |
| 基础服务 | 约 505 MiB | 取媒体组中 MySQL、Redis、API 与 Web 的合计。HTTPS 登录和持久化重启通过 |
| media | 约 603 MiB | 签名上传、读取字节、拒绝匿名读草稿 |
| observe | 约 872 MiB | 监控目标和 Grafana 正常。[告警](evidence/alarm.json)在停机后 81.41 秒触发，重启后 28.46 秒解除 |
| events | 约 1564 MiB | 三次发布、互动、通知、撤回 |
| search | 约 2571 MiB | 三次增量索引，首篇 2.84 秒可查，撤回后立即过滤 |
| full | 约 2804 MiB | 全新卷上同时运行 16 个容器，七个监控目标健康 |
| kind | 约 1.73 GiB | 两副本共享规则、旧实例 200/503/503、升级回退、Worker 独立扩缩、MySQL PVC 重启 |

全量复验使用 KF_PROJECT=knowflow-clean 和 KF_TAG=m27-online，以新项目名创建空卷。创建三名演示用户和四篇公开文章，额外生成一篇私有媒体草稿。每轮发布一篇新文章，经 HTTPS 轮询 Feed 后再查询搜索，读者点赞后依次检查操作状态、实际关系和作者通知，最后撤回并复查搜索。时间从发布或点赞请求发出前开始，含网络和约 100 ms 的轮询间隔。未开启模型，摘要不可用符合预期。未连接真实 OSS。

| [20 次实测](evidence/full-samples.json) | P50 ms | P95 ms | 最大值 ms |
| --- | ---: | ---: | ---: |
| 最新 Feed | 11 | 31 | 49 |
| 搜索 | 633 | 1661 | 1674 |
| 点赞关系 | 29 | 74 | 291 |
| 作者通知 | 384 | 626 | 746 |

全新卷共 68 条事件，计数、分发、通知、搜索、知识五组共 340 条回执。未处理死信、未决互动、重复事件通知均为零。25 篇文章计数和位图复查差异为零。

[首轮](evidence/full-first.json) 中一篇从未发布的媒体草稿没有计数键，被对账工具误报。修复仅允许未发布、事实为零、位图正常且确实无键的情形。发布投影从事件键读取文章 ID，为无人阅读的新文创建零值，重放时按当前事实重算。新增用例检查已发布文章缺键、草稿损坏、重复回放。[同卷复验](evidence/full-second.json) 中 52 篇文章差异为零，175 条事件对应 875 条回执。随后执行上述全新卷验证。小规模串行旅程不能用于估算饱和吞吐。
