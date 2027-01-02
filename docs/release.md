# 交付与发布检查

代码、演示与报告可分开核对。版本仍为未发布候选。GitHub Actions 只验证和上传指定的测试产物，不创建版本、不部署线上环境、不读取个人云密钥。

## 自动化

[工作流](../.github/workflows/verify.yml) 对推送和 PR 运行 gofmt、vet、竞态检测、Go 与前端构建、脚本编译、Compose 配置、原始压测结果校验和本地集成。集成使用 macOS arm64、Go 模块指定的工具链、Node 24、Chromium、MySQL 8.4、Redis、Kafka、MinIO 和 Elasticsearch。安装方式与哈希见 [ci-deps.sh](../scripts/ci-deps.sh)。首轮运行需下载较大依赖。手动勾选 release 或推送 v 开头的标签会追加真实 CDC 演练与长压测，结果在 local-acceptance 产物中。请在独立分支或手动调度检验候选，避免用正式标签试跑。

本地从干净检出开始，确认依赖与仓库版本一致。测试只启动独立的临时数据库与回环服务，使用约定的 bin 目录输出，不要混用不同轮次的结果。

```sh
test -z "$(gofmt -l cmd internal)"
go vet ./...
go test -race -count=1 ./...
go build -o bin/ ./cmd/...
python3 scripts/smoke.py bin/api
(cd web && npm ci && npm run build && npx playwright install chromium --only-shell)
KF_TEST_SEARCH=1 KF_BROWSER=1 KF_EVAL=1 KF_OBSERVE=1 KF_COMPARE=1 KF_FAULTS=1 python3 -u scripts/mysql_test.py
python3 scripts/cdc_test.py
KF_TEST_SEARCH=1 KF_LOAD=cold python3 -u scripts/mysql_test.py
KF_TEST_SEARCH=1 KF_LOAD=full python3 -u scripts/mysql_test.py
python3 scripts/release.py --local-only
```

本地检查拒绝缺轮次、超时延、超错误率、缺恢复记录和评测不达标的结果。仅复查仓库的压测附件可运行 `python3 performance/report.py`。各次故障恢复时间受调度、组再平衡和机器负载影响。

## 需要独立授权的检查

以下动作不得由普通 CI 执行。确认目标环境、数据范围、付费授权和预算后才运行。外部密钥不放入仓库或命令历史。

1. 按[评测说明](../evaluation/README.md)在同一提交上执行 80 题真实生成及人工复核，另核对自动拦截的 20 题。私密保存原始响应，补充实际账单成本和复核理由。脚本不会自动编造评分。
2. 在私有测试桶配置 README M09 中的 OSS 变量，并显式设置 KF_OSS_TEST_BUCKET 为同一测试桶名。运行下方带构建标签的测试。它只上传新生成的 1 像素 PNG，检查公开拒绝和授权读取，清理本轮新建的两个随机对象。另在目标浏览器验证桶的跨域规则。
3. 完成[全量部署与双副本演练](../deploy/README.md)，运行 `python3 deploy/verify.py full --samples 20`。授权的模型评测与部署验证分开，演练默认不启用模型。
4. 运行完整检查，核对各项证据来自同一候选提交。最后人工检查 GitHub Actions 状态、演示视频、两种视口、数据对账、恢复步骤和监控告警，记录环境、版本与负责人。

```sh
go test -count=1 -tags ossintegration -run '^TestPrivateOSS$' ./internal/media && git rev-parse HEAD > bin/oss-verified
python3 scripts/release.py
```

任一授权、证据或人工复核缺失时保留候选状态。发现越权、内容泄露、重复计数或已确认操作丢失时停止发布，保留现场并按[故障手册](recovery/README.md)恢复、对账和复测。

## 演示与回看

[演示视频](demo.mp4) 为本机基础组的 1280×800 无声浏览器录屏。使用独立空白演示环境，按部署说明导入演示账号并安装 Playwright 后运行 `node web/tests/demo.mjs` 可重新录制并替换本地视频。该脚本创建文章并改变账号关系。带引用的答疑流程见[桌面截图](web/citation-1440.png)和[手机截图](web/citation-390.png)，其中模型响应为本地测试数据。
