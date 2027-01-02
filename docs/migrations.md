# 数据与接口升级

迁移器从 Go 二进制内嵌的 SQL 读取版本，每个文件一条语句。运行 `bin/migrate` 前先在独立库校验备份恢复。迁移器成功退出后才能启动 API 和 Worker。应用进程会核对已执行文件和校验值，校验失败应先核对版本、备份及实际结构。禁止修改旧 SQL、手工擦掉 dirty 标记或通过回滚应用删除业务表。

| 版本 | 主要变化 | 升级检查 |
| --- | --- | --- |
| 001–003 | 用户唯一约束、可空密码、用户资料与编号分配 | 旧账户保持原 ID 和用户名，空密码哈希一律禁止登录 |
| 004–009 | 草稿、发布快照、事务事件、操作记录、文件和引用 | 先准备私有桶，核对草稿与公开路径隔离 |
| 010–014 | 评论树、互动命令、关系和消息 | 旧客户端不能把 202 直接视为已生效 |
| 015–018 | 消费回执、死信、审计 | 开启 ROW binlog，独立配置 CDC 账户和位点存储 |
| 019–023 | 访问去重、用户序号、对账与分发 | 从事实库重建计数和位图，切换 Feed 策略前检查分发覆盖 |
| 024–027 | 索引构建、知识快照、模型用量和私有回答 | 创建新索引、核对别名与权限，按事件范围回补旧文章 |

升级到带密码的账户时，先停止只接受用户名的旧写入实例。对外保留 /api/v1，注册请求至少含 username、password 和 confirm_password。文章版本与草稿 revision 独立。注册结果不明时先查用户名，禁止自动补发。文章、评论与互动重试使用原 operation_id。

## 备份与恢复验证

将连接凭据置于受保护的 MySQL 客户端配置，备份也必须限制读取权限。以下命令中的 knowflow_verify 应为本次新建的空库。

```sh
umask 077
mysqldump --defaults-file="$MYSQL_CONFIG" --single-transaction --set-gtid-purged=OFF knowflow > .local/backup.sql
mysql --defaults-file="$MYSQL_CONFIG" -e 'CREATE DATABASE knowflow_verify'
mysql --defaults-file="$MYSQL_CONFIG" knowflow_verify < .local/backup.sql
mysql --defaults-file="$MYSQL_CONFIG" knowflow_verify -e 'SELECT COUNT(*) FROM users; SELECT COUNT(*) FROM article_versions; SELECT COUNT(*) FROM schema_migrations WHERE dirty'
```

对照原库关键记录和备份时间，先将迁移器和候选版本指向恢复库，复查账号、文章、互动和权限。原地滚动仅适用于数据库版本兼容的两个镜像。若旧二进制拒绝新迁移历史，则停止写入，评估备份后新增数据的回补路径，优先发布向前兼容的修复版。回滚独立的应用镜像不会撤销数据库写入。对象文件、JWT 私钥和 CDC 位点需独立备份。
