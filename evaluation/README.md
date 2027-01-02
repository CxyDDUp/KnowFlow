# 搜索与问答验收

先按仓库说明构建并安装集成依赖。以下命令仅操作一次性服务，评测结果写到 bin/evaluation.json。

```sh
go build -o bin/ ./cmd/...
KF_TEST_SEARCH=1 KF_EVAL=dev python3 scripts/mysql_test.py
KF_TEST_SEARCH=1 KF_EVAL=1 python3 scripts/mysql_test.py
```

dev.txt 用于调试。独立验收集 corpus.txt 每篇首行列标题与五个查询，后续六行按小标题、正文、问题、参考要点保存，问号行列两道无答案题。按文件顺序以 Markdown 一级标题和换行还原版本 1。检索进程只读文章 ID 和问题。每篇另测一次撤回后提问和一次恢复后使用旧版本提问，分别要求 404 和 409。

[本地原始结果](local.json) 来自 Apple Silicon 16 GB、MySQL 8.4 和 Elasticsearch 8.19.3 单分片、无副本、CJK 分词。文章标签过滤固定十篇，每个查询有一个相关文档，按轮换顺序各请求一次，延迟含回环 HTTP。NDCG@10 取首个正确名次 r 的 1/log₂(r+1)，前十未命中为 0。BM25、热度加权、加权加时间衰减均为 1.0，Recall@10 也均为 1.0。样本小且主题分明，无法证明排序改进。384 维字符向量与 BM25 按 RRF 融合，前五段在每篇六段中命中 60/60，撤回与旧版各拦截 10/10。该分数只衡量召回，不能推断回答质量。

## 真实模型与人工复核

仅在授权付费并设置 DEEPSEEK_API_KEY 和 KNOWFLOW_AI_DAILY_TOKENS 后，可在验收命令前另设 KF_PAID_EVAL=1。使用独立临时 API，默认 deepseek-flash、temperature 0、禁用思考、最多 1024 输出 Token，预算按本次临时数据库计算，重新创建环境会清空用量。脚本拒绝覆盖 bin/review.jsonl，请先归档旧记录。每行记录首字与完成毫秒、结果状态、用量和引用。根据实际账单补 cost，缺账单留空。中断与超时分别按 state 统计，供应端统一错误无法细分时保留原错误。

逐行对照原文和参考要点填写 correct 布尔值、supported 有定位且确实支持结论的引用数、reason 复核理由。执行 `python3 scripts/review.py`，少题、错序、缺复核或未达 51/60、19/20、引用准确率 95% 均失败。保留失败行与原始记录，调参只用调试集。本次无授权密钥与预算，生成、拒答、引用准确率、时延、成本及人工结论均待验证。
