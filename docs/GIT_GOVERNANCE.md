# GIT_GOVERNANCE — pgacl-preset

## 1. 身份

- repo-local：`notebook <tiankongzhise@163.com>`（`git config` 本地设置，不用 `--global`）。
- 发现非此身份的提交：暂停 push，询问用户；不得擅自改写历史。
- GitHub Web/API squash merge 产生的 `tiankongzhise` 身份 merge commit 属例外，不算漂移。

## 2. 远端与传输

- 唯一远端：`origin = git@github-tk:tiankongzhise/pgacl-preset.git`（SSH，`github-tk` 为 ~/.ssh/config 既有别名）。
- SSH-first：clone/fetch/pull/push 全走 SSH；不得静默 fallback HTTPS。
- HTTPS + token（Windows 凭据 `github-tk`）**仅**用于 GitHub API：PR、branch protection、release、状态查询等。
  token 不得写入 remote URL、不得入仓、不得入日志。

## 3. 分支、PR 与 main 保护

- `main` 是唯一集成分支。禁止直接在 main 工作区修改要入库的内容；一切修改必须走分支 + PR。
- PR 默认 squash merge；CI required check `verify` 必须成功后才允许合并。
- main 禁止 direct push、force push、删除；采用线性历史。
- branch/PR/integration/freshness/open-main-PR gate 细节见 `docs/BRANCHING.md`。
- push、merge、删除分支、修改远端保护均按当次用户授权执行。

目标 branch protection（政策，不等于实时状态）：

| 项 | 要求 |
|---|---|
| required status check | `verify` |
| strict/up-to-date | true |
| pull request required | true |
| required approvals | 0 |
| enforce admins | true |
| linear history | true |
| force pushes / deletions | false / false |

核验命令：`go run ./tooling/ghprotect -check`。远端实时配置的权威是 GitHub，需要时现场查询。

## 4. commit 规范

详见 `docs/COMMIT_MESSAGES.md`。要点：中文摘要 + Conventional type 前缀 +
结构化正文（为什么/变更/边界/验证）+ 无 AI 署名。

push 前本地门禁：`python scripts/check_prepush.py`。该门禁检查 outgoing commit、
whitespace、文档/秘密/产物治理、AGENTS mutation、go test 与前端语法；失败不得 push。

## 5. 秘密卫生

- `.gitignore` 必须覆盖：`*.pem`、`*.db`、`*.db-*`、`admin_initial_password.txt`、`dist/`、`.smoke/`、`*.exe`、`*.test`、`tooling/bin/`。
- 构建/运行产物生命周期与 smoke 真实 PG 清理顺序见 `docs/ARTIFACT_GOVERNANCE.md`；产物即使被 `git add -f` 强制加入，也必须被检查脚本拒绝。
- push 前跑 `python scripts/check_prepush.py`（其中包含 `bash scripts/check_docs.sh` 的秘密扫描与产物入库检查）。
- 任何真实主机密码/token 只存在于：Windows 凭据管理器、部署目录运行时文件。文档中只允许写非秘密事实（如 RDS 主机名）。
