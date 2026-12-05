# DEVELOPMENT — pgacl-preset

## 1. 环境

- Go 1.27+（开发机实测 go1.27.1 windows/amd64）
- 无 CGO 需求（modernc.org/sqlite 纯 Go）
- 可选：能连 PostgreSQL 的网络（联调用）

## 2. 命令（工作目录=仓库根）

| 用途 | 命令 |
|---|---|
| 拉依赖 | `go mod tidy` |
| 单元测试 | `go test ./...` |
| 运行（开发） | `go run ./cmd/pgacl-preset` |
| Windows 构建 | `go build -o dist/pgacl-preset.exe ./cmd/pgacl-preset` |
| Linux 构建 | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o dist/pgacl-preset-linux-amd64 ./cmd/pgacl-preset` |
| 一键构建双平台 | `bash scripts/build.sh`（产物在 `dist/`，含拷贝好的 `web/`） |
| 静态检查 | `go vet ./...` |
| 文档链接/秘密扫描 | `bash scripts/check_docs.sh` |
| worktree 并行状态 | `bash scripts/worktree_status.sh` |
| push 前本地门禁 | `python scripts/check_prepush.py` |
| 真实 PG 联调 | 先启动服务，再 `go run ./tooling/pgtest` |
| smoke 账本检查 | `go run ./tooling/smokeclean -dir .smoke` |
| smoke PG 清理并删除沙箱 | `go run ./tooling/smokeclean -dir .smoke -clean -remove-dir` |

## 3. 运行布局

```
<部署目录>/
  pgacl-preset(.exe)     二进制
  web/                   前端（与二进制同目录，不嵌入）
  pgacl.pem              首启自动生成（0600，勿入仓勿外泄）
  pgacl.db               SQLite，首启自动建
```

首启控制台打印一次初始管理员密码；遗忘后用 `PGACL_ADMIN_PASSWORD` 环境变量重启即重置。

## 4. 开发约定

- Go：`gofmt` 标准格式；错误带上下文 wrap；不处理每个可预见的错误分支，错误边界在 api/main。
- 注释仅写非显然原因；导出符号注释按 godoc 惯例简写。
- 前端：无构建链，2 空格缩进，中文界面文案，fetch 封装在 `app.js` 顶部。
- 任何 PG SQL 拼接：标识符 `pq.QuoteIdentifier`、字面值 `pq.QuoteLiteral`，禁止 fmt.Sprintf 直插。
- 变更聚焦当前任务；不夹带无关重构；main 工作区不做直接入库修改，一切修改走分支 + PR，详见 `docs/BRANCHING.md`。
- 多 worktree 并行开发必须先建 `.worktree-task.md`，并用 `bash scripts/worktree_status.sh` 检查；
  任务卡格式、热点文件与冲突治理见 `docs/WORKTREE_GOVERNANCE.md`。
- 测试/工具/构建产物生命周期见 `docs/ARTIFACT_GOVERNANCE.md`：开发工具优先 `go run`，
  不在仓库根目录长期保留 exe；`dist/` 只保留最新构建；`.smoke/` 必须先清 PG 账本再删除。

## 5. 联调约束（红线重述）

真实 PG 联调只允许通过本工具的 API/二进制操作，且只触及其创建的带前缀对象。
smoke/integration 的 preset 必须使用 `db_prefix=pgacl_smoke_`；`pgtest` 固定项目名
`pgtest_demo1` / `pgtest_agentdemo`，使真实数据库与角色均含 `pgacl_smoke_pgtest` 标识。
禁止用超管手工执行任何 DDL/DCL 修改实例上其他对象。验证「零影响」方法：
联调前后各查一次 `pg_database`/`pg_roles` 清单对比，差异必须恰好等于本工具创建/删除的对象。

## 6. 目录

```
cmd/pgacl-preset/   main
internal/           config keymgr secrets store auth pgadmin api
web/                前端三件
scripts/            build.sh check_docs.sh worktree_status.sh
tooling/pgtest      真实 PG 联调驱动（windows only，不进产品路径）
tooling/smokeclean  smoke 账本检查/PG 清理工具（不进产品路径）
tooling/ghsetup     GitHub API 辅助工具（windows only，不进产品路径）
tooling/wincredread 开发期凭据读取工具（windows only，不进产品路径）
docs/               治理与文档
dist/               构建产物（gitignore）
```
