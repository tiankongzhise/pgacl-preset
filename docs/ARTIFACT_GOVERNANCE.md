# ARTIFACT_GOVERNANCE — 测试与构建产物治理

本文是测试、冒烟、联调和工具构建产物的权威规则。目标是：产物可再生、边界可识别、
秘密不滞留、真实 PG 测试对象可追踪且可清理。

## 1. 基本原则

1. **源码入库，产物不入库**：`cmd/`、`internal/`、`web/`、`tooling/` 源码是权威来源；
   编译出的 exe、`dist/`、`.smoke/` 都只是可再生产物。
2. **优先生成即用**：开发工具优先 `go run ./tooling/<tool>`，不把 exe 长期放在仓库根目录。
3. **测试对象必须可识别**：凡是 smoke/integration 在真实 PG 中创建的数据库和角色，名称必须含
   `smoke` 标识，不得与真实业务对象使用同一命名形态。
4. **账本先于目录**：只要 `.smoke/pgacl.db` 可能登记真实 PG 对象，删除 `.smoke/` 前必须先完成 PG 清理。
5. **忽略不是治理**：`.gitignore` 只是第一道防线；`scripts/check_docs.sh` 必须机器拒绝产物被强制入库。

## 2. 产物分类与生命周期

| 类别 | 位置 | 权威来源 | 生命周期 | 是否可入库 |
|---|---|---|---|---|
| 产品构建产物 | `dist/` | `scripts/build.sh` | 只保留本地最新一次构建；下次构建前整目录重建 | 否 |
| 本地 smoke 沙箱 | `.smoke/` | 手工或 smoke 命令运行时生成 | 清理真实 PG 后整体删除；下次 smoke 重建 | 否 |
| CI smoke 临时目录 | runner 上 `/tmp/smoke` | CI workflow | job 结束自然销毁 | 否 |
| 开发工具源码 | `tooling/<tool>/` | Git | 长期维护 | 是 |
| 开发工具临时二进制 | `tooling/bin/` | `go build` | 即用即删；优先不用二进制而 `go run`；不得放仓库根目录 | 否 |
| 真实 PG 联调对象 | `pgacl_smoke_pgtest*` | `.smoke` 或联调 SQLite 账本 | 测试结束必须删除并做零影响对比 | 不适用 |
| PEM/SQLite/日志 | `*.pem`、`*.db`、运行日志 | 运行时生成 | 随沙箱生命周期清理；不得复制入仓 | 否 |

## 3. 真实 PG smoke/integration 命名

凡会触碰真实 PostgreSQL 的 smoke/integration：

- preset 的 `db_prefix` 必须是 `pgacl_smoke_`；
- `pgtest` 固定项目名：
  - `pgtest_demo1`
  - `pgtest_agentdemo`
- 因此真实对象形态为：
  - 数据库：`pgacl_smoke_pgtest_demo1`、`pgacl_smoke_pgtest_agentdemo`
  - 角色：`pgacl_smoke_pgtest_demo1_admin`、`pgacl_smoke_pgtest_demo1_ro`、自定义角色等。

禁止用生产形态 `pgacl_` 前缀做 smoke/integration 测试。若历史对象不带该标识，只能依据对应
SQLite 账本和项目记录通过本工具清理；不得凭名称相似手工删除其他对象。

## 4. `.smoke` 清理顺序

`.smoke/pgacl.db` 是真实 PG 对象账本，`.smoke/pgacl.pem` 是解密 preset 凭据所需密钥。删除目录前必须：

```bash
# 1. 只检查，不修改
go run ./tooling/smokeclean -dir .smoke

# 2. 清理账本登记的 active/error 项目；成功后删除目录
go run ./tooling/smokeclean -dir .smoke -clean -remove-dir
```

`smokeclean` 安全边界：

- 默认检查模式不修改 PG、不删除目录（打开账本时可能按当前版本执行本地 schema migration）；
- `-clean` 只处理 SQLite `projects` 中 `active/error` 项目及对应 `accounts` 角色；
- 所有数据库/角色仍由 `pgadmin.DropProject` 的预设前缀校验保护；
- 任一项目清理失败时不删除 `.smoke/`，保留账本用于重试；
- `-remove-dir` 只接受目录名 exactly `.smoke`；缺少账本或密钥时拒绝自动删除。

## 5. `dist` 最新快照规则

- `dist/` 表示“本地最新一次构建结果”，不是历史产物仓库；多 worktree 时按 worktree 隔离，同一 worktree 内只保留最新一份。
- `scripts/build.sh` 开始时清空并重建整个 `dist/`；不得把手工文件放进 `dist/` 长期保存。
- 需要对照 release 时，以 GitHub Release 附件为准；本地 `dist/` 只用于当前开发对照。

## 6. 开发工具二进制规则

优先命令：

```bash
go run ./tooling/ghsetup ...
go run ./tooling/pgtest
go run ./tooling/wincredread ...
go run ./tooling/smokeclean ...
```

确需临时二进制时：

- 输出到 ignored 的 `tooling/bin/`；
- 文件名必须带工具名，不得放仓库根目录；
- 任务结束即删除；
- 禁止把二进制当成文档或交付物传递。

## 7. 机器强制

`scripts/check_docs.sh` 必须拒绝 tracked files 中出现：

- `*.exe`、`*.test`
- `dist/**`
- `.smoke/**`
- `*.pem`、`*.db`、`*.db-wal`、`*.db-shm`、`*.db-journal`

即使有人用 `git add -f` 绕过 `.gitignore`，检查也必须失败。

## 8. 当前清理责任

- 开发者：每次 smoke/联调结束后确认无 active/error 项目，再清理沙箱。
- 集成者：合并涉及测试工具的 CR 前检查本文规则是否更新、脚本是否通过。
- 用户：真实 PG 凭据只放 Windows 凭据管理器或部署环境，不入仓、不入对话。
