# DECISIONS — pgacl-preset

格式：`### D-xxxx 标题`；每条必须有 `- 状态：approved|proposed|rejected|superseded`。
机器检查只认 heading 与状态行；正文记录证据、理由、替代方案和影响。

### D-0001 跳过线框/高保真/Demo 三道设计门

- 状态：approved
- 日期：2026-12-04
- 证据：用户在问答中明确选择「直接实现，成品验收（推荐）」。
- 理由：简单内部工具，仅 4 个页面；用户首轮需求已含完整产品与部署描述。
- 影响：成品验收门保留；若后续 UI 大幅扩展需重估。

### D-0002 技术栈选型

- 状态：approved
- 日期：2026-12-04
- 决策：Go 标准库 net/http 路由 + modernc.org/sqlite（纯 Go）+ lib/pq + x/crypto/bcrypt + vanilla HTML/JS。
- 理由：交叉编译无 CGO；lib/pq 导出 QuoteIdentifier/QuoteLiteral 利于 DDL 防注入；依赖最少。
- 替代：pgx/v5（不导出 literal quoting）、mattn/go-sqlite3（CGO 阻碍交叉编译）、gin/chi（收益不足）。

### D-0003 密钥与凭据模型

- 状态：approved
- 日期：2026-12-04
- 决策：AES-256-GCM 加密密码入 SQLite；32B 密钥 PEM armor 存文件，位置由 `PGACL_KEY_PATH` 指定；
  缺失时自动生成到二进制同目录 `pgacl.pem` 并 os.Setenv + Windows setx 持久化尽力而为；
  会话内存态；管理员初始密码控制台打印一次，`PGACL_ADMIN_PASSWORD` 可重置。
- 风险记录：PEM 丢失则已存密码不可恢复 → 备份两件套（db+pem）写入 ARCHITECTURE §8。

### D-0004 权限粒度 SELECT/INSERT/UPDATE/DELETE 四列细分

- 状态：approved
- 日期：2026-12-04
- 证据：用户问答明确选择，否决了推荐的读/写两列简化方案。
- 影响：矩阵 UI 四列；写权限连带序列 USAGE；default_grants 同四列。

### D-0005 仓库本地身份与 AI 署名

- 状态：approved
- 日期：2026-12-04；正式确认：2026-12-05
- 决策：repo-local `notebook <tiankongzhise@163.com>`。
- 证据：用户在 2026-12-05 明确选择「确认固定身份」；此前证据为用户在 tiankongzhise 账号既有仓库同一身份惯例。
- AI 署名：commit 起草即不带任何 AI 署名，push 前无署名可剥离。
- 处理：发现其他作者身份时暂停 push 并询问，不得擅自改写历史。

### D-0006 仓库公开性与 LGPL-2.1 only

- 状态：approved
- 日期：2026-12-05
- 决策：仓库保持 public，许可证采用 `LGPL-2.1 only`。
- 证据：用户在 License 选择中明确填写「LGPL-2.1 only」。
- 影响：新增 `LICENSE`，README 不再描述为“私有内部工具”；Copyleft 边界为 LGPL-2.1 only，不自动扩展到 later version。

### D-0007 main 保护、PR/CI 门禁与 AGENTS 约束区 mutation

- 状态：approved
- 日期：2026-12-05
- 决策：`main` 禁止 direct push/force push/delete；一切入库修改走分支 + PR；PR 必须 CI `verify` 成功；PR required approvals=0；采用线性历史。
- 证据：用户明确要求「禁止直接在 main 上直接修改，一切修改走分支，pr 进 main。对 main 设置保护。禁止 push」「明确要求 ci 成功」，并选择「0 人审批（推荐）」。
- AGENTS mutation 授权：用户明确要求「阅读本地 agents 治理技能 对本项目做一次检查。哪些是有问题的。在 cr-0005 中一起解决」，其中 main 保护约束需要写入 AGENTS 约束区；本 CR 对 AGENTS 的 mutation 仅限新增 main/PR/CI 门禁政策摘要，并同步信息区 Git 原则/文档地图；不改动 AI 署名、作者身份、PG 红线或秘密边界条文。
- 影响：仓库治理文档、`tooling/ghprotect` 与 GitHub branch protection 必须一致；远端实时配置仍需现场核验。
