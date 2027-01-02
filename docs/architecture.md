# KnowFlow 架构与数据流

## 请求与异步投递

```mermaid
flowchart LR
  Web[React 与 Vite] -->|HTTPS| Edge[Nginx]
  Edge -->|同源 API| API[Gin API 多副本]
  API -->|事务与可见性| DB[(MySQL 8.4)]
  API -->|会话、限流、计数| Redis[(Redis)]
  API -->|签发短期地址与文件校验| S3[MinIO 或 OSS]
  Web -->|签名 PUT| S3
  API -->|版本化命令| Kafka[Kafka]
  Kafka -->|reactions| Reactions[互动消费者]
  Reactions -->|事实和 Outbox| DB
  DB -->|Outbox binlog| CDC[Debezium]
  CDC -->|knowflow.events| Kafka
  Kafka --> Workers[通知、计数、Feed、搜索和知识消费者]
  Workers -->|回执、投影、死信| DB
  Workers --> Redis
  Workers --> ES[(Elasticsearch)]
  API -->|搜索、段落召回| ES
  Workers -->|摘要| AI[授权模型]
  API -->|问题与当前证据| AI
  API -->|核验后的 SSE| Web
```

发布事务生成不可变快照和 Outbox，撤回使当前状态立即变为不可见。缓存按文章与版本复用快照，每次请求先查当前状态，搜索结果与引用同样要重新授权。Redis 内的计数可以重建，认证会话丢失后必须重新登录。试验环境支持同步互动和内联通知，正式事件部署通过独立消费者投影。

## 数据关系

```mermaid
erDiagram
  users ||--o{ articles : authors
  articles ||--o{ article_versions : publishes
  articles ||--o{ article_operations : retries
  articles ||--o{ media : owns
  media ||--o{ media_refs : binds
  articles ||--o{ comments : receives
  users ||--o{ comments : writes
  comments o|--o{ comments : replies
  users ||--o{ reactions : acts
  articles ||--o{ reactions : receives
  reactions ||--o{ reaction_ops : orders
  users ||--o| user_ordinals : maps
  articles ||--o{ article_views : visits
  users ||--o{ follows : follows
  users ||--o{ follows : followed
  users ||--o{ feed_entries : reads
  articles ||--o{ feed_entries : distributes
  outbox ||--o{ event_receipts : projects
  outbox ||--o{ notifications : creates
  users ||--o{ notifications : receives
  article_versions ||--o| knowledge : indexes
  article_versions ||--o{ answers : grounds
  users ||--o{ answers : asks
```

图中含业务逻辑关联。数据库实际外键及唯一约束以 [迁移](../internal/platform/database/migrations) 为准。id_slots 分配雪花编号时隙。schema_migrations 登记版本和校验值。replay_log、dead_letters、rebuild_runs、counter_diffs、index_builds 和 model_usage 分别服务恢复、构建与预算审计。

## 事件契约

Kafka 主题 knowflow.reactions 使用关系键对命令分区。载荷包含 user_id、article_id、kind、operation_id、version、active。每个用户的操作标识唯一，请求按期望状态执行。queued 表示队列受理，applied 表示关系已写入。superseded 表示已有更高版本，failed 表示无法生效。unconfirmed 时应查询原操作再用原标识恢复。

knowflow.events 的键为 Outbox 的 aggregateid，值为原始 payload。下面的示例表示一条关注事件。

```json
{
  "id": "120001",
  "aggregate": "follow",
  "key": "41:52",
  "type": "follow.changed",
  "version": 1,
  "trace_id": "server-generated-request-id",
  "created_at": "2027-01-01T00:00:00Z",
  "data": {"user_id": "41", "author_id": "52", "active": true}
}
```

事件 ID 用十进制字符串传输。消费前按事件身份核对数据库载荷，回执键为 consumer 和 event_id。只有事务提交后才提交偏移，坏消息按消费者、主题、分区和偏移隔离。版本化索引防止旧快照覆盖新版。通知只存引用，读时检查可见性。

| 事件 | 投影方式 |
| --- | --- |
| article.published、article.withdrawn、article.deleted | 更新关注流与搜索，新发布版本可构建摘要和段落 |
| article.viewed | 按去重访问更新浏览计数 |
| reaction.like、reaction.favorite | 基于事实关系刷新计数与位图，收藏不通知作者 |
| comment.created、comment.deleted | 更新评论数，新增时按目标投递通知 |
| follow.changed | 更新关注分发关系，关注时通知作者 |

新增事件应先部署兼容消费者，再启用生产者。事件类型和字段见 [写入结构](../internal/platform/outbox/event.go) 与各业务事务。重放流程见 [恢复手册](recovery/README.md)。
