# 投递与恢复

API 和互动 Worker 在写入事实数据的同一事务中插入 outbox。Debezium 只捕获这个表。事件键为 aggregateid，同一对象保持分区，消费者以事件 ID 去重，业务版本用于判断状态。消息中心只保留引用。文章标题、公开状态和评论是否已删除在访问时重新检查。

## 本地隔离验证

测试使用 MySQL 8.4、Kafka 4.4 的 KRaft 与 Connect standalone、JDK 和 Debezium 3.8.0.Final。Kafka 4.4 与 Debezium 3.4.3 的指标组件不兼容。plugin.path 应指定包含插件子目录的父目录。以下命令在仓库根目录执行。

```sh
mkdir -p bin/connect38
curl -fLsS https://repo.maven.apache.org/maven2/io/debezium/debezium-connector-mysql/3.8.0.Final/debezium-connector-mysql-3.8.0.Final-plugin.tar.gz -o bin/mysql-cdc.tar.gz
echo '0ab07ee41046a84dc5afd5f9741aedb1247f0f9eb0fd64b858ca7f4c7166c034  bin/mysql-cdc.tar.gz' | shasum -a 256 -c - && tar -xzf bin/mysql-cdc.tar.gz -C bin/connect38
go build -o bin/ ./cmd/...
python3 scripts/cdc_test.py
```

脚本创建独立的回环端口、随机密码、临时数据目录和受限数据库用户。验证首次快照、实时写入、Worker 被终止并重启、按范围重放、故障重试和死信修复。不要将临时环境的无 TLS 设置用于生产。

## 部署要求

1. MySQL 启用 ROW Binlog 和完整行镜像。保留时间覆盖停机与恢复时间。迁移成功后再启动写入服务。outbox 按追加方式写入，消费完成前保留原始数据。
2. 创建 knowflow.events 和 knowflow.reactions 业务主题。knowflow.schema-history 使用单分区，长期保留。生产配置副本数和最小同步副本，限制主题和管理端访问。
3. 使用 outbox.properties 作连接器模板。通过部署环境提供 database.hostname、database.port、database.user、database.password、database.include.list、table.include.list 和 schema.history.internal.kafka.bootstrap.servers。只捕获目标库的 outbox 表，指定唯一 database.server.id。使用受控的凭证提供器和加密连接。Connect 保存独立的 offset 与 schema history，禁止用清空 offset 的方式处理普通故障。
4. API、Worker 注入 KNOWFLOW_MYSQL_DSN 和 KNOWFLOW_KAFKA_BROKERS。分别运行 bin/worker -role reactions 与 bin/worker -role notifications。消费者提交 MySQL 后再提交 Kafka 偏移。处理超过重试次数后写入 MySQL dead_letters 并输出 worker.dead_letter 错误日志。数据库无法记录死信时不提交进度。

## 恢复命令

在受限维护环境运行。用实际事件 ID 范围替换示例。inspect 的 pending 按范围统计通知组缺少的回执，dead 是所有未解决死信的数量。结合 Kafka 消费组积压、Connect 任务状态和 Binlog 保留时间判断故障点。

```sh
bin/worker -role inspect -from 100 -to 200
bin/worker -role replay -from 100 -to 200 -operator "$USER"
bin/worker -role redrive -consumer notifications -partition 0 -offset 123 -operator "$USER"
```

先修复原因，再重放。replay 只处理缺少回执的事件，保留 replay_log。未结束的记录表示需要核查的中断任务。redrive 按组、分区和偏移读取原始死信，使用 MySQL 中的业务操作或事件核对，成功后标记处理时间和操作者。互动命令使用 reactions 组。重新检查积压和去重结果。重放不会调用外部推送服务。
