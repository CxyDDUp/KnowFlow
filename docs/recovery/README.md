# 故障恢复记录

本地 Apple Silicon、MySQL 8.4、Redis 8、Kafka 4.4 单节点、Debezium MySQL 3.8、Elasticsearch 8.19.3、MinIO。命令只针对脚本创建的私有进程和临时数据目录。计时从发起恢复动作开始，到断言实际业务结果为止，单次观测不能推算服务承诺。[依赖实测](recovery.json) 和 [CDC 实测](cdc.json) 保留原始秒数。

```sh
go build -o bin/ ./cmd/...
python3 scripts/smoke.py bin/api
KF_TEST_SEARCH=1 KF_FAULTS=1 python3 scripts/mysql_test.py
python3 scripts/cdc_test.py
```

| 注入及故障时表现 | 恢复动作与实际核对 | 秒 |
| --- | --- | ---: |
| MySQL 停止，存活 200、就绪 503，另起进程耗尽重试退出 | 重启原数据目录，在原 API 查到 alice 并新注册 offline | 1.277 |
| Redis 断开，登录和个人信息 503，公开 Feed 可读 | 空库启动，旧凭据 401，新登录有效，reconcile 修复后差异为零 | 0.277 |
| Kafka 停止，取消点赞返回 503，操作未确认，旧关系保留 | 重启同一日志目录和消费者，用原操作 ID 重试并核实取消，再次点赞最终为 1 | 5.781 |
| 搜索停机，查询 503，期间仍能发布、读正文和撤回 | 使用原索引目录重启，按事件范围回放 search 和 knowledge，当前文章可查，撤回文章无命中且摘要 404 | 15.248 |
| 强制停止通知消费者，再写一条事件 | 重启消费者，三条回执与通知一致，重复回放无新增 | 45.080 |
| 通知写入触发故障，重试耗尽后进入死信 | 修复触发器，按分区与偏移重投，第四条回执与通知一致并记录操作者 | 0.035 |
| 停止 CDC 后写第五条，inspect 报一条积压 | 以原位点重启连接器，五条回执和五条通知 | 3.546 |

媒体场景另验错类型、越权绑定、替换、撤回不可读和五个孤儿清理。发布事务在写事件失败时回滚，修复后并发重复操作只产生一份快照。模型未配置时正文可读，真实模型中断和恢复尚未验证。进程停机由 smoke 和 Go 测试验证，集群升级与回滚单列。

## 操作顺序

先核对 /livez、/readyz 和受保护指标，保留日志中的请求 ID、事件范围、消费者与时间。恢复 MySQL 原数据卷，校验迁移状态。若需恢复备份，先导入空库并核对表数量和业务主键，在确认恢复点后再切换。禁止在未知状态下清空数据库或会话存储。

Redis 恢复后要求丢失会话重新登录。先用 `bin/reconcile -operator 值班人` 检查，确认范围后加 `-repair`，再只读复查。Kafka 恢复后先核实原操作状态。用 `bin/worker -role inspect -consumer notifications` 确认积压，按确切范围执行 `-role replay -consumer notifications -from 起始事件 -to 结束事件 -operator 值班人`。已隔离的问题先修复再用 `-role redrive -consumer notifications -partition 分区 -offset 偏移 -operator 值班人`，随后核对回执、业务关系与通知数。搜索可运行 bin/index 重建别名。业务读写和对账通过后方可结束演练。
