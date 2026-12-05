# WORKTREE_GOVERNANCE — pgacl-preset

版本：v1（2026-12-05，CR-0002 批准后建立）

本文是 git worktree 并行开发的操作规则。`GIT_GOVERNANCE.md` 管身份、远端、分支与 push 授权；
本文管本机多个 worktree 的可见性、合并顺序与冲突治理。

## 1. 基本布局

- 主工作区：`E:\github\pgacl-preset`，作为 main 集成基线、验收与状态更新入口。
- 并行工作区：`E:\github\pgacl-preset-worktrees\<task-slug>`。
- 一个需求一个分支、一个 worktree；分支命名沿用 `feat|fix|chore|docs/<kebab>`。
- 功能开发原则上不直接在主工作区进行；主工作区只做集成、验收、状态更新与少量经用户确认的热修复。
- push、PR merge、删除分支仍按 `GIT_GOVERNANCE.md` 与 `docs/BRANCHING.md` 的当次授权执行；本文不扩大授权。所有入库修改必须走分支 + PR，main 工作区只做集成核验，不做直接修改。

## 2. 任务卡（每个非 main worktree 必填）

非 main worktree 在开始实现前必须创建根目录 `.worktree-task.md`。该文件是本机运行态登记：

- 不提交、不合并，由根目录 `/.worktree-task.md` gitignore 规则忽略；
- 只记录非秘密信息；
- 任务完成后的长期事实进入 commit、PR、CR 与 `docs/PROJECT_STATUS.md`，不以任务卡为长期档案。

固定格式为扁平 `key: value` 行，不使用嵌套 YAML：

```yaml
branch: feat/example
worktree: E:/github/pgacl-preset-worktrees/example
cr: CR-0003
status: active
owner: 用户或执行 agent 标识
created_at: 2026-12-05
summary: 一句话说明本 worktree 做什么
scope: internal/api,web/app.js
exclusive_files: web/app.js
merge_after: CR-0002
verification: 尚未验证 / 最近实测命令与结果
notes: 非秘密补充信息
```

规则：

- `status` 只允许 `active` / `ready` / `blocked` / `merged` / `abandoned`。
- `cr` 无对应 CR 时写 `none`；实质变更应先有 CR。
- `scope`、`exclusive_files`、`merge_after` 用英文逗号分隔；没有则写 `none`。
- `branch` 必须与 worktree 实际分支一致；`worktree` 路径也会被脚本规范化后校验。
- `verification` 在准备合并前必须写真实执行过的命令与结果；未运行就写未运行。

## 3. 一键查看状态

命令：

```bash
bash scripts/worktree_status.sh
```

脚本枚举 `git worktree list --porcelain`，输出每个 worktree 的分支、HEAD、dirty、相对本地 main 的
ahead/behind、最近 commit，以及任务卡中的 CR/status/summary/scope/exclusive_files/merge_after/verification。

- 非 main worktree 缺任务卡、必填字段缺失、status 非法或 branch 不一致时，脚本以非零码退出。
- 脚本只读本机仓库，不访问远端，不执行 merge/rebase。
- 脚本不打印 `notes`，降低误写秘密后的暴露面。

## 4. 高热点文件

以下文件并行修改时必须先登记并遵守合并顺序：

- `docs/PROJECT_STATUS.md`：单一状态权威；功能 worktree 不直接修改。由于 main 已禁止直接修改，合并后的状态补记也必须通过短生命周期 `docs/status-*` 分支 PR 完成。
- `internal/store/store.go`：SQLite migration 顺序敏感。
- `internal/api/api.go`、`web/app.js`：路由与前端单文件热点。
- `AGENTS.md`、`docs/PRD.md`、`docs/ARCHITECTURE.md`：治理/需求/架构基线。

功能 worktree 的验证证据先写 `.worktree-task.md`；合并入 main 后由集成侧按 `docs/BRANCHING.md` 的状态补记 PR 流程把最终状态写入 `docs/PROJECT_STATUS.md`。

## 5. 合并顺序

发生文件重叠时，默认顺序：

1. 用户或任务卡 `merge_after` 明确声明的依赖优先；
2. 治理/接口契约类 docs 分支先于依赖它的实现分支；
3. hotfix 先于普通 feature；
4. 先创建的 worktree 先合并；
5. 范围更小、验证更完整的分支优先；
6. 凡涉及 SQLite migration 的分支不并行合并，必须严格串行。

「先合并」指先合入 main。后续分支必须在自己的 worktree 中把最新 main 合并回本分支、解决冲突并重新验证后，
才进入 ready。不得直接在 main 工作区替功能分支解决大段语义冲突，不得 force push main。

## 6. 冲突治理

- **普通文本冲突**：由该需求分支 owner 在自己 worktree 中合并 main 后解决；解决后重跑相关验证。
- **SQLite migration 冲突**：禁止简单取两边或机械排序。后合并分支必须把自身 migration 放到已入主 migration 之后，
  并确认既有数据库升级路径不变。已发布版本中出现过的 migration 顺序不得再改。
- **语义冲突**：Git 无冲突但行为互相影响时暂停合并，由 owner 与集成者对照 PRD/ARCHITECTURE 判断；
  改变已批准基线时先更新或新增 CR 并经用户批准。
- **`PROJECT_STATUS.md` 冲突**：功能分支一律放弃自己对该文件的修改，以 main 为准；最终状态由集成侧通过状态补记 PR 更新。
- **任务卡**：不入库，不产生 Git 冲突；内容过期由对应 worktree owner 更新。

## 7. CR 编号

- CR 编号由主工作区/集成协调者统一分配。
- 新建 CR 前检查 main 的 `docs/changes/` 与各未清理 worktree 的任务卡，避免重号。
- 若并行阶段仍发生重号，后合并分支在进入 ready 前改号并同步修正引用；不重写已推送/已合并历史。

## 8. 生命周期

1. 创建 worktree/branch；
2. 创建 `.worktree-task.md`，登记 scope 与热点文件；
3. 实施并持续更新 verification；
4. 完成后置 `ready`；
5. 合并后未清理前置 `merged`；
6. 用户确认后清理 worktree/branch；放弃需求置 `abandoned` 并写原因。

## 9. 边界

任务卡是本机运行态登记，适配当前单机单管理员开发方式；它不解决跨机器协同可见性。若未来多机并行开发，
需要另开 CR 升级为 PR/issue 或远端可同步登记机制。
