# DECISIONS — pgacl-preset

格式：D-编号 | 日期 | 状态 | 决策 | 证据/理由 | 替代方案

## D-0001 跳过线框/高保真/Demo 三道设计门
- 日期 2026-12-04，状态：已批准（用户在问答中明确选择「直接实现，成品验收（推荐）」）
- 理由：简单内部工具，仅 4 个页面；用户首轮需求已含完整产品与部署描述。
- 影响：成品验收门保留；若后续 UI 大幅扩展需重估。

## D-0002 技术栈选型
- 日期 2026-12-04，状态：已批准（随首轮需求与实现推进）
- 决策：Go 标准库 net/http 路由 + modernc.org/sqlite（纯 Go）+ lib/pq + x/crypto/bcrypt + vanilla HTML/JS。
- 理由：交叉编译无 CGO；lib/pq 导出 QuoteIdentifier/QuoteLiteral 利于 DDL 防注入；依赖最少。
- 替代：pgx/v5（不导出 literal quoting）、mattn/go-sqlite3（CGO 阻碍交叉编译）、gin/chi（收益不足）。

## D-0003 密钥与凭据模型
- 日期 2026-12-04，状态：已批准（用户首轮需求明确指定）
- 决策：AES-256-GCM 加密密码入 SQLite；32B 密钥 PEM armor 存文件，位置由 `PGACL_KEY_PATH` 指定；
  缺失时自动生成到二进制同目录 `pgacl.pem` 并 os.Setenv + Windows setx 持久化尽力而为；
  会话内存态；管理员初始密码控制台打印一次，`PGACL_ADMIN_PASSWORD` 可重置。
- 风险记录：PEM 丢失则已存密码不可恢复 → 备份两件套（db+pem）写入 ARCHITECTURE §8。

## D-0004 权限粒度 SELECT/INSERT/UPDATE/DELETE 四列细分
- 日期 2026-12-04，状态：已批准（用户问答明确选择，否决了推荐的读/写两列简化方案）
- 影响：矩阵 UI 四列；写权限连带序列 USAGE；default_grants 同四列。

## D-0005 仓库本地身份与 AI 署名
- 日期 2026-12-04，状态：待用户确认（PROJECT_STATUS U2），实践中先行采用
- 决策：repo-local `notebook <tiankongzhise@163.com>`。
  证据：用户在 tiankongzhise 账号既有仓库（china-division-codes 等）同一身份惯例；
  不继承全局 russell-helen 身份（属其他账号场景）。
- AI 署名：commit 起草即不带任何 AI 署名，push 前无署名可剥离；与用户多数项目惯例一致
  （证据：ai-price-calculate、china-division-codes git log 全量无署名）。
