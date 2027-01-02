# 模块复盘

下面按历史提交回看设计、容易出错的情形和可重复的验证。早期提交保留原分支历史。各模块验证范围以相应报告为准，提交本身不代表已达到发版门槛。

| 模块 | 设计理由与主要风险 | 测试入口 |
| --- | --- | --- |
| [M01](https://github.com/CxyDDUp/KnowFlow/commit/fadc8aaf24c0a0840879095cfcb0680c1ef13b92) | 用 Go Module 锁定项目路径。新环境要先核对工具链与模块版本。 | `go build ./cmd/...` |
| [M02](https://github.com/CxyDDUp/KnowFlow/commit/95df45211a9b06e11f75f9eb322bba77d4392b58) | 双索引减少用户名查询开销。返回内部对象会让调用者绕过同步修改状态。 | `go test ./internal/identity` |
| [M03](https://github.com/CxyDDUp/KnowFlow/commit/48d40ed53df80a2c35663451efb679fb2a4ade6c) | 用仓库锁保护注册和改名。同名并发容易漏掉第二个索引的冲突。 | `go test -race ./internal/identity` |
| [M04](https://github.com/CxyDDUp/KnowFlow/commit/1873bee79ea1607acbb59c5e621b641226a0cc6c) | HTTP 入口严格校验请求。重复键和已写入的异常响应很容易被忽略。 | `go test ./internal/httpapi` |
| [M05](https://github.com/CxyDDUp/KnowFlow/commit/f2adaf8b15eea46b7fef93cba4cdcb48e138161e) | 停机前先停止接流量。读请求和在途写入需要不同的退出时机。 | `scripts/smoke.py` |
| [M06](https://github.com/CxyDDUp/KnowFlow/commit/9c627c250a810c9be1d36c127e633fd44a85faa4) | 唯一键裁决并发注册。断线时切换到内存会造成身份分叉。 | `scripts/mysql_test.py` |
| [M07](https://github.com/CxyDDUp/KnowFlow/commit/ebe034e1e568360170e40d2ff8af2eab49ac9706) | 设备有独立会话。刷新凭据复用必须撤销对应的令牌链。 | `scripts/accounts_test.py` |
| [M08](https://github.com/CxyDDUp/KnowFlow/commit/ce3289280a97d66233e909ee1cfc423b5b2126a1) | 草稿与发布快照分离。重复发布和事务回滚不能多出第二个版本。 | `scripts/articles_test.py` |
| [M09](https://github.com/CxyDDUp/KnowFlow/commit/9acec7cbc56fc0141783c6a6c9a4b95a24607dc6) | 上传到暂存区，校验后保存为私有对象。旧上传地址不可改写已发布文件。 | `scripts/media_test.py` |
| [M10](https://github.com/CxyDDUp/KnowFlow/commit/3663cc1e03fcec3b26fe5b9269752c3f1b462ef2) | 一层回复保留目标。删除父评论时不能误删整串回复。 | `scripts/comments_test.py` |
| [M11](https://github.com/CxyDDUp/KnowFlow/commit/ee98d63e94752e27f0bcc4ec87c81f09fb50bd3f) | 用命令版本排序点赞与收藏。队列确认和数据库可见之间有时间差。 | `scripts/reactions_test.py` |
| [M12](https://github.com/CxyDDUp/KnowFlow/commit/c78d2314b79a53729aca85c12d97275c462ccbe5) | 通知只保存引用。撤回后读消息需要重查目标，全部已读要限定上界。 | `scripts/social_test.py` |
| [M13](https://github.com/CxyDDUp/KnowFlow/commit/150370c399fcf9803112011ba061d8d5893db3cc) | 业务写入和事件同事务。投递重试必须依靠回执避免重复通知。 | `scripts/cdc_test.py` |
| [M14](https://github.com/CxyDDUp/KnowFlow/commit/b2f54cf433f342a0dd80ed22b32c35d27403b255) | 连续序号让位图保持紧凑。把雪花编号直接当偏移会浪费大量空间。 | `go test ./internal/counter` |
| [M15](https://github.com/CxyDDUp/KnowFlow/commit/84b8fdae5016ae231f5dc0fd30645e933c780d30) | 以 MySQL 事实修复投影。重建期间的新写入不能被旧快照覆盖。 | `scripts/counters_test.py` |
| [M16](https://github.com/CxyDDUp/KnowFlow/commit/59a517ba8407f6f5f98cb344fd4673063a52a22d) | 按关注规模选择推或拉。跨用户游标和取消关注需要单独校验。 | `scripts/feed_test.py` |
| [M17](https://github.com/CxyDDUp/KnowFlow/commit/215e3c806c44ab69ee5345bbe7f2443a4e097485) | 合并热点读并复查当前可见性。跨实例失效通知丢失不能泄露撤回文章。 | `scripts/feed_test.py` |
| [M18](https://github.com/CxyDDUp/KnowFlow/commit/881a543fceeccd67b0f05fe04c23fa7c3c66db63) | 共享令牌桶统一多实例配额。身份字段去空白后再限流。 | `scripts/limits_test.py` |
| [M19](https://github.com/CxyDDUp/KnowFlow/commit/6349c582cf133064afb0d90f7cb6c57c1f6154a3) | 用 PIT 固定翻页条件。索引延迟和筛选变化都可能使旧结果失效。 | `scripts/search_test.py` |
| [M20](https://github.com/CxyDDUp/KnowFlow/commit/316a18c8de4b6b00bf1e33da620a7b9fa0c4c4bc) | 按版本准备段落并预留模型预算。服务不可用时不能生成虚假摘要。 | `go test ./internal/knowledge` |
| [M21](https://github.com/CxyDDUp/KnowFlow/commit/77bf832a846042bdcc0b0005f3ac03b3c8730754) | 证据限定在当前版本。引用字节范围、回答归属和撤回要同时检查。 | `scripts/search_test.py` |
| [M22](https://github.com/CxyDDUp/KnowFlow/commit/393703e4c1da44ac8b147ac34a023cf7a51e350c) | 分离参考标注和检索输入。样本区分度过低时不能宣称排序改进。 | `scripts/evaluate.py` |
| [M23](https://github.com/CxyDDUp/KnowFlow/commit/11960376f0bd677fa0bb3caebeaf9c04c0cf1553) | 页面保留未提交内容，令牌留在内存。上传失败、重复发布和刷新后关系是主要检查点。 | `web/tests/journeys.mjs` |
| [M24](https://github.com/CxyDDUp/KnowFlow/commit/74ee3bfb40fdb92dd275bf0a26ff6807b5d6ad36) | 用固定路由标签聚合指标。追踪跨异步边界时避免记录用户正文。 | `scripts/observe_test.py` |
| [M25](https://github.com/CxyDDUp/KnowFlow/commit/aac8c992c17f8bfab0188c536022db7822774914) | 用恢复后的业务结果结束计时。连接成功时队列可能还未追平。 | `scripts/faults.py` |
| [M26](https://github.com/CxyDDUp/KnowFlow/commit/6dcf9f20662d310afc3c9e412b333c96c11b11d3) | 按发布版本缓存快照。命中后仍需确认版本，延迟比较须同时看尾部与积压。 | `scripts/load_test.py` |
| [M27](https://github.com/CxyDDUp/KnowFlow/commit/0ef25a0c839bb60bc38bbfccae8ab87c3b850a54) | 分开部署 API 与消费者。迁移、密钥、实例替换和持久卷需要各自验证。 | `deploy/kind/check.py` |
| [M28](https://github.com/CxyDDUp/KnowFlow/commits/main/.github/workflows/verify.yml) | 普通测试不使用个人凭据。发布质量还必须单独核对授权模型和人工复核结果。 | `.github/workflows/verify.yml` |
