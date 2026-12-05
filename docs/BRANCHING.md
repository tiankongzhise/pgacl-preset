# BRANCHING — 分支、PR 与 main 门禁

本文是远端分支与 PR 集成的权威规则。`WORKTREE_GOVERNANCE.md` 只管本机 worktree/任务卡；本文管分支生命周期、main 保护、PR/CI 门禁与合并顺序。

## 1. 核心规则

1. `main` 是唯一集成交汇点。
2. 禁止直接在 main 工作区修改要入库的内容；一切修改都从分支进 PR。
3. PR 必须目标 `main`，CI required check `verify` 成功后才能 squash merge。
4. main 禁止 direct push、force push、删除；采用线性历史。
5. 未获用户当次授权，不得 push、merge、删除远端分支或修改远端保护。

## 2. 分支生命周期

- 分支命名：`feat|fix|chore|docs/<kebab>`；release 准备用 `release/vX.Y.Z`。
- 一个需求一个分支；短分支合并后不复用。
- 分支创建前必须同步最新 `origin/main`；并行开发还必须创建本机 worktree 任务卡。
- 合并后删除远端/本地分支与 worktree 前，必须确认 tip 已合并或无独有提交，并按当次用户授权执行。

## 3. feature freshness

活跃分支在 push、开 PR 或继续新增工作前，必须满足：

```text
origin/main 是当前分支 HEAD 的 ancestor
```

若 main 已前进，先把 main 合并/rebase 回本分支（默认 merge，不改写已推送历史），解决冲突并重跑验证。

## 4. open-main-PR gate

只要存在其他 base 为 `main` 的 open PR，就不得开始新的 feature 工作或推新的 integration PR。必须先：

1. 合并或关闭该 PR；
2. 若合并，确认 main CI 结果；
3. 其他活跃分支同步新 main；
4. 相关检查通过后继续。

当前分支自己的 integration PR 不阻塞自己，但会阻塞其他分支。base 非 main 的 PR 不触发该门禁。无法查询 open PR 时按 fail-closed 处理。

## 5. integration queue

同一时刻只允许一个 integration：

1. 分支同步最新 `origin/main`；
2. 本地验证通过；
3. push 分支并开 PR；
4. PR CI `verify` 成功；
5. squash merge；
6. main CI 成功；
7. 其他活跃分支同步新 main；
8. 再开始下一个 integration。

merge commit CI 是事后结果，也必须核对；不得“点开 merge 就当结束”。

## 6. squash 与 commit

- 默认 PR squash merge，保持 main 线性历史。
- squash commit 使用中文摘要 + Conventional type + 结构化正文（为什么/变更/边界/验证），不得带 AI 署名。
- GitHub Web/API squash 产生的 GitHub 身份 merge commit 是既有例外；不得利用该例外绕过本地作者政策。

## 7. PROJECT_STATUS 更新流

`PROJECT_STATUS.md` 仍由集成侧维护，但直接改 main 已禁止：

- 功能分支不直接修改 `PROJECT_STATUS.md`，验证证据先写 `.worktree-task.md`。
- 合并后如需补状态，创建短生命周期 `docs/status-<topic>` 分支，通过 PR 更新。
- 若状态重构本身是 CR 一部分，可在该 CR 分支修改结构，但不得写入尚未发生的 merge/CI 结果。

## 8. 机器检查

本地 push 前门禁：

```bash
python scripts/check_prepush.py
```

远端保护核验：

```bash
go run ./tooling/ghprotect -check
```

这些检查是门禁辅助；最终权威仍是 GitHub branch protection 与 PR Checks。
