# pgacl-preset 项目操作规则

<!-- CONSTRAINTS:BEGIN -->

> ⚠️ **AI 署名约定**（AI Signature Policy）：commit message 不带 AI 署名。
> 记录于 2026-12-04（项目初始化）：本项目 commit 全部由 agent 起草，起草时即不写入
> Co-Authored-By / Generated with / 🤖 等任何 AI 署名，因此 push 前无署名可剥离。
> 约定：push 前必须剥离署名（实践中通过"起草即不带"实现）。
> 修改约定请直接编辑本行。

> ⚠️ **贡献者身份约定**（Author Identity Policy）：仓库本地身份固定为
> `notebook <tiankongzhise@163.com>`（`.git/config` 本地设置，证据：用户在
> tiankongzhise 账号下既有仓库 china-division-codes 的同一身份惯例）。
> 发现其他作者的提交：暂停 push 并询问用户，不得擅自改写历史。
> 约定：push 前必须统一作者。
> 修改约定请直接编辑本行。

> ⚠️ **PostgreSQL 操作红线**（最高优先级，不可违反）：
> 本工具及开发者**只允许创建/修改/删除由本工具自身创建的数据库与角色**——判定标准：
> 对象在本地 SQLite `projects`/`accounts` 表中有记录 **且** 名称带预设前缀（默认 `pgacl_`）。
> 禁止：修改任何非本项目创建的数据库/角色/模式；修改 PostgreSQL 实例级默认设置
> （含 template1/postgres 库、public schema 全局权限、实例参数）；删除或变更 supabase
> 等依赖 public 授权体系的外部项目数据库。违反此红线即停止操作并报告用户。

> ⚠️ **秘密信息边界**：PostgreSQL 超管密码、项目账号密码、GitHub token、PEM 密钥
> 一律不得进入 git 仓库、文档、commit message 或对话明文。`.gitignore` 必须覆盖
> `*.pem`、`*.db`、`*.db-*`、`dist/`、`admin_initial_password.txt`。


> ⚠️ **main 保护与 PR/CI 门禁**（Main Protection Policy）：
> `main` 禁止 direct push、force push、删除和直接工作区修改入库；一切入库修改必须从分支创建 PR，
> 且 CI required check `verify` 成功后才能 squash merge。PR required approvals=0（单管理员现实），
> 但“必须走 PR + CI 成功”不得绕过。详细规则见 `docs/BRANCHING.md` 与 `docs/GIT_GOVERNANCE.md`。
> 修改约定必须先更新 DECISIONS 并经用户批准。

<!-- CONSTRAINTS:END -->

## 最低阅读顺序

1. `docs/PROJECT_STATUS.md`（当前阶段/验证快照/未决项）
2. 按任务类型读文档地图中的专门文档

## 项目事实摘要

- 目标：PostgreSQL 权限自助管理工具。预设多组超管连接（加密存储），登录后选择预设，
  按「一个项目 = 一个数据库」创建带前缀的数据库，自动生成管理员/只读账号，支持自定义
  账号的表级 SELECT/INSERT/UPDATE/DELETE 细分授权。全部正向授权，不依赖 public 授权体系。
- 用户：单管理员（单租户，无多用户体系）。
- 技术形态：Go 后端（单二进制）+ 纯 HTML/JS 前端（`web/` 目录，不嵌入二进制）+
  SQLite 本地存储（modernc.org/sqlite 纯 Go 驱动，支持交叉编译）。
- 平台：开发=Windows，生产=Linux amd64。
- 非目标：多租户、非本工具创建的数据库管理、public 体系迁移工具、列级权限、非 public schema 授权管理。
- 详细需求见 `docs/PRD.md`，架构见 `docs/ARCHITECTURE.md`。

## 文档地图

| 文件 | 内容 | 何时读/写 |
|---|---|---|
| `docs/PROJECT_STATUS.md` | 当前阶段、验证快照、批准状态、未决事项 | 每次会话开始先读；main 集成侧在合并/验收后写 |
| `docs/PROJECT_DISCOVERY.md` | 项目事实、证据、技术判断 | 查发现依据；新证据时写 |
| `docs/PRD.md` | 需求、流程、页面/接口、验收标准 | 涉及需求判断必读；实质变更走 CR |
| `docs/ARCHITECTURE.md` | 模块边界、数据模型、PG 授权实现细节 | 改后端/授权逻辑前必读 |
| `docs/DEVELOPMENT.md` | 环境、构建/运行/测试命令 | 查命令；命令变化即写 |
| `docs/TEST_PLAN.md` | 测试用例与验收清单 | 验收/补测试时 |
| `docs/DECISIONS.md` | 决策与批准证据（D-xxxx 编号） | 决策依据查询；每个决策写入 |
| `docs/GIT_GOVERNANCE.md` | 分支/远端/身份/push 授权边界 | git 操作前 |
| `docs/BRANCHING.md` | 分支生命周期、main 保护、PR/CI 门禁、integration queue | 建分支/开 PR/合并前必读 |
| `docs/CI_CD.md` | CI 触发、required check、release 边界 | 改 workflow/合并/发版前必读 |
| `docs/VERSIONING.md` | VERSION/tag/CHANGELOG/release 流程 | 发版或版本变化前必读 |
| `docs/INFORMATION_AUTHORITY.md` | 信息权威来源与 registry | 新增文档/事实归属变化时必读 |
| `docs/THREAT_MODEL.md` | 安全资产、信任边界、泄漏响应 | 处理凭据/安全变更前必读 |
| `docs/WORKTREE_GOVERNANCE.md` | 多 worktree 任务卡、合并顺序、冲突治理 | 并行开发/建 worktree/解决冲突前必读 |
| `docs/ARTIFACT_GOVERNANCE.md` | 测试/工具/构建产物生命周期、smoke 命名与清理 | 构建、smoke、真实 PG 联调、清理产物前必读 |
| `docs/COMMIT_MESSAGES.md` | commit 规范（中文、结构化正文） | 提交前 |
| `docs/changes/CR-*.md` | 已批准基线的实质变更 | 每实质变更一件 |

## 核心不变量

1. **正向授权**：对项目数据库只授予明确声明的权限；每个项目库单独 `REVOKE ALL FROM PUBLIC`，
   不使用、不修改 PG 实例级 public 默认授权。见 ARCHITECTURE §4。
2. **边界自限**：所有 DDL/DCL 操作前校验目标对象在 SQLite 中有记录且名称带预设前缀。
3. **加密存储**：超管密码与项目账号密码以 AES-256-GCM 加密存 SQLite，密钥在 PEM 文件
   （环境变量 `PGACL_KEY_PATH` 指向），密钥不入库、不入仓。
4. **不嵌资产**：`web/` 前端文件与二进制同目录部署，不进 go:embed，便于单独修改。
5. 事实单一权威来源：易变状态只写 PROJECT_STATUS，本文件不含"当前"状态。

## Git 原则

- 远端 SSH-first：`git@github-tk:tiankongzhise/pgacl-preset.git`（`github-tk` 为 ~/.ssh/config 既有别名）。
  HTTPS token（Windows 凭据管理器 `github-tk`）仅用于 GitHub API（建仓库/issue/PR/merge），不得写入 remote URL。
- commit：中文摘要 + Conventional Commits type 前缀 + 结构化正文（为什么/变更/边界/验证），详见 COMMIT_MESSAGES.md。
- push/merge 按当次用户授权执行；main 只接受 PR squash 合并且 `verify` 必须成功，禁止 direct push，详见 `docs/BRANCHING.md`。
- 多 worktree 并行开发：非 main worktree 开工前必须有 `.worktree-task.md`；状态检查用
  `bash scripts/worktree_status.sh`，详见 `docs/WORKTREE_GOVERNANCE.md`。

## 验证原则

- 真实命令见 DEVELOPMENT.md；未运行不宣称通过。
- 验证快照写 PROJECT_STATUS 并标注日期；并行开发时功能分支先写 `.worktree-task.md`，
  由 main 集成侧合并/验收后统一写 PROJECT_STATUS；CI/远端状态以仓库外事实来源为准。
- PG 联调验证只允许通过本工具自身 API/二进制操作其创建的资源。

## 变更控制

对已批准的页面、流程、数据模型、权限模型、API、部署方式的实质变更：先建
`docs/changes/CR-<id>.md`（原因、原/新行为、影响、回滚、状态 proposed/approved/rejected）。
用户明确授权的变更可作批准证据；仅创建 CR 文件不是批准。

## Definition of Done / Review Packet

- 产物与文档一致；可运行项附真实验证结果（未运行明确标注）；无未解释高优先级缺陷。
- 每阶段结束输出一页内 Review Packet：完成与产物入口 / 验证与置信度 / ≤3 项待决定 / 风险 / 当前门与下一步。
