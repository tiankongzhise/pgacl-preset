# GIT_GOVERNANCE — pgacl-preset

## 1. 身份

- repo-local：`notebook <tiankongzhise@163.com>`（`git config` 本地设置，不用 `--global`）。
- 发现非此身份的提交：暂停 push，询问用户；不得擅自改写历史。
- GitHub Web 端 squash/merge 产生的 `tiankongzhise` 身份 merge commit 属例外，不算漂移。

## 2. 远端与传输

- 唯一远端：`origin = git@github-tk:tiankongzhise/pgacl-preset.git`（SSH，`github-tk` 为 ~/.ssh/config 既有别名）。
- SSH-first：clone/fetch/pull/push 全走 SSH；不得静默 fallback HTTPS。
- HTTPS + token（Windows 凭据 `github-tk`）**仅**用于 GitHub API：建仓库、issue、PR、merge 查询与操作。
  token 不得写入 remote URL、不得入仓、不得入日志。

## 3. 分支与推送

- 主分支 `main`。初始化阶段经用户授权直接推 main（首轮需求已含 push 授权）。
- 日常变更：`feat|fix|chore|docs/<kebab>` 短分支 + PR squash；是否经 PR 视用户当次授权。
- 禁止：force push main、改写已推送历史、未经用户授权的 push/merge。

## 4. commit 规范

详见 `docs/COMMIT_MESSAGES.md`。要点：中文摘要 + Conventional type 前缀 +
结构化正文（为什么/变更/边界/验证）+ 无 AI 署名。

## 5. 秘密卫生

- `.gitignore` 必须覆盖：`*.pem`、`*.db`、`*.db-*`、`admin_initial_password.txt`、`dist/`、`.smoke/`、`*.exe`、`*.test`、`tooling/bin/`。
- 构建/运行产物生命周期与 smoke 真实 PG 清理顺序见 `docs/ARTIFACT_GOVERNANCE.md`；产物即使被 `git add -f` 强制加入，也必须被检查脚本拒绝。
- push 前跑 `bash scripts/check_docs.sh`（含秘密扫描与产物入库检查）。
- 任何真实主机密码/token 只存在于：Windows 凭据管理器、部署目录运行时文件。文档中只允许写非秘密事实（如 RDS 主机名）。
