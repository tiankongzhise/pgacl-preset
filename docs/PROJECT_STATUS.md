# PROJECT_STATUS — pgacl-preset

> 本文件是唯一权威的项目易变状态来源。AGENTS.md 不写"当前"状态。
> 三层时间语义：当前快照只写仓库/人工控制状态；CI、远端 SHA、open PR、branch protection 等外部可变事实只记录查询入口；验证结果作为带日期的历史观察保留。

## 当前快照

| 项 | 值 |
|---|---|
| 阶段 | 生产发布/部署（设计三门用户已批准跳过，证据 D-0001） |
| 状态 | **v0.5.0 已发版**；CR-0008 Agent WebUI 契约入口、使用指南、token 状态拆分与预设导航已随 v0.5.0 可用于生产部署；待生产部署与上线复核 |
| 下一门 | 生产部署与上线复核 |

## 外部可变事实索引

| 外部事实 | 权威来源/查询方式 | 何时必须核对 |
|---|---|---|
| PR Checks 与 main CI | GitHub Actions / PR Checks | merge 前、merge 后、发版前 |
| open main PR | GitHub Pulls API 或仓库 PR 列表 | 新建 feature/integration 前 |
| main branch protection | `go run ./tooling/ghprotect -check` 或 GitHub API | 改保护政策后、怀疑被绕过时 |
| 远端 main SHA/tags | `git ls-remote origin` | push/merge/release 前 |
| Release 附件 | GitHub Release/API | 发版验收时 |

## 验证快照（带日期的历史观察；不代表当前 HEAD）

| 日期 | 命令 | 结果 |
|---|---|---|
| 2026-12-04 | `go version` / `git --version` | go1.27.1 windows/amd64 / 2.56.1 可用 |
| 2026-12-04 | ssh 别名检查 | `github-tk` 存在于 ~/.ssh/config |
| 2026-12-04 | `go test ./...` | 5 包全部 ok（api/keymgr/pgadmin/secrets/store） |
| 2026-12-04 | `go vet ./...` / `gofmt -l` | 通过 / 无输出 |
| 2026-12-04 | `bash scripts/build.sh` | dist/ 双产物：PE32+ Windows exe、ELF x86-64 静态 Linux |
| 2026-12-04 | Windows 冒烟（.smoke，:18080） | pem/db 自动生成、setx 持久化、初始密码打印、登录 401/200、静态资产 200 |
| 2026-12-04 | `go run ./tooling/pgtest`（真实阿里云 RDS PG 18.6） | **35/35 通过**：建项目/正向隔离/public 收口/未来表默认权限/四粒度矩阵/序列连带/收敛重放/边界负例/删除项目；库与角色清单精确回到基线（零影响实证） |
| 2026-12-04 | `node --check web/app.js` | 语法通过 |
| 2026-12-04 | push 前守卫扫描 | 无 AI 署名；单一作者 notebook <tiankongzhise@163.com>；远端空仓库 |
| 2026-12-04 | 矩阵筛选/批量功能浏览器实测（30 表夹具项目 uimo） | 通配符 `user_*` 精确过滤 10/30；列头「全/反」批量严格作用于筛选行（user 行 20 勾选、log/order 行 0）；保存后经 API 复核 10 表 SELECT+INSERT 精确落库、零误授 |
| 2026-12-04 | 白屏 bug 回归修复（`boot()` 在 hash 已是 `#/login` 时不触发 `route()`） | 修复后登录页/项目页/矩阵渲染实测正常 |
| 2026-12-04 | 筛选匹配模式实测（页面内 eval） | 纯文本包含/`*_01` 后缀/`user_*` 前缀/多组逗号分隔全部正确；确认「只能左匹配」为浏览器缓存旧版资产所致 |
| 2026-12-04 | 静态资产 `Cache-Control: no-cache`（curl 实测） | `/` 与 `/app.js` 均带 header；`If-Modified-Since` 重验证正确返回 304 |
| 2026-12-04 | 多自定义账号授权独立性（API 实证） | u1=10表SI / u2=1表S 互不影响；后端本就按账号独立，问题仅在 UI 呈现 |
| 2026-12-04 | 矩阵标签页+权限概览浏览器实测 | 标签切换 matrix 正确易主；概览列显示「10 表：读10 增10」「1 表：读1」与实际授权一致 |
| 2026-12-04 | GitHub Actions CI（commit 3f94975） | **首次即绿**：check_docs/go test/Linux 原生冒烟（首页/no-cache/pem 0600/初始密码流/登录 401+200）/Windows 交叉编译 |
| 2026-12-04 | release workflow + Release v0.1.0 | 成功：linux tar.gz 5084KB / windows zip 5129KB 附件在库（API 实证） |
| 2026-12-04 | 日志/审计设施端到端实测 | `pgacl.log` 双写生效；请求日志含 status/ms/ip；`login_failed` 带 IP 落审计；模拟降级文件 2 条→UI 计数→一键导回→文件消失→条目正确落位→导入动作自身被审计；审计页 44 行渲染/筛选正常 |
| 2026-12-04 | `git push -u origin main` | 成功（SSH 别名 github-tk） |
| 2026-12-04 | 默认权限提示文案变更后：`node --check web/app.js` / `bash scripts/check_docs.sh` | 通过；UI 明确仅项目管理员 `<db>_admin` 建表触发默认权限 |
| 2026-12-04 | 连接信息展示变更后：`node --check web/app.js` | 通过；预设/项目详情新增「数据库地址」「端口」独立行并保留原「主机 host:port」行 |
| 2026-12-04 | 本轮 UI 修正提交前：`go test ./...` / `bash scripts/check_docs.sh` / `node --check web/app.js` / `bash scripts/build.sh` | 全部通过；dist/ 双平台产物重建成功 |
| 2026-12-04 | CR-0001 授权矩阵未保存提醒：mock API 浏览器实测 + `go test ./...` / `bash scripts/check_docs.sh` / `node --check web/app.js` / `bash scripts/build.sh` | 通过：勾选后出现未生效警告、还原后消失、保存后消失；dirty 切 tab 弹窗，「留在当前标签」保留编辑态，「丢弃并切换」后原账号恢复已保存状态；批量操作也触发警告；dist/ 双平台产物重建成功 |
| 2026-12-04 | v0.1.1 release workflow + Release API 核查 | 成功：PR CI verify 与 release 均 success；linux tar.gz 5220668B / windows zip 5268657B 附件在库 |
| 2026-12-05 | CR-0002 合并前验证：`bash scripts/check_docs.sh` / `go test ./...` / `go vet ./...` / `bash -n scripts/worktree_status.sh` / `bash scripts/worktree_status.sh` | 全部通过；脚本正确枚举 main、agent-access、worktree-governance 三个 worktree |
| 2026-12-05 | CR-0003 真实阿里云 RDS PG 18.6 联调：`go run ./tooling/pgtest` | **61/61 通过**：原 35 项基线 + agent 契约/provisioning/token 一次性/custom 未来表默认权限/feedback valid/rejected/revoke/preset 删除保护；最终数据库与角色清单精确回到基线 |
| 2026-12-05 | CR-0003 合并后 main 验证：`go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/check_docs.sh` / `bash scripts/build.sh` | 全部通过；Windows PE32+ 与 Linux ELF x86-64 产物重建成功 |
| 2026-12-05 | push 前守卫扫描 | 无 AI 署名；待推送作者均为 notebook <tiankongzhise@163.com> |
| 2026-12-05 | v0.2.0 CI/release workflow + Release API 核查 | 成功：main CI success；release success；linux tar.gz 5259397B / windows zip 5307535B 附件在库 |
| 2026-12-05 | CR-0004 真实阿里云 RDS PG 18.6 联调：`go run ./tooling/pgtest` | **61/61 通过**：所有对象均为 `pgacl_smoke_pgtest_*`；最终数据库与角色清单精确回到基线 |
| 2026-12-05 | CR-0004 本地验证：`go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/check_docs.sh` / `bash scripts/build.sh` | 全部通过；force-add exe 负例按预期失败；dist 只含本次最新双平台构建 |
| 2026-12-05 | CR-0004 smokeclean 正向验证与直接只读复核 | active 项目清理成功；`.smoke` 删除；`pgacl_smoke_pgtest*` 与旧 `pgacl_aaa*` 对象数均为 0 |
| 2026-12-05 | CR-0005 PR #4/main 验证：`ci/verify`、main CI、`bash scripts/check_docs.sh`、`go test ./...`、`go vet ./...`、`node --check web/app.js`、`bash scripts/build.sh`、`go run ./tooling/ghprotect -check` | PR #4 verify success；main commit 56b7c53 CI success；本地全部通过；main protection 复核 required_check=verify、approvals=0、enforce_admins=true、linear_history=true、force_push/deletion disabled |
| 2026-12-06 | v0.2.1 release prep 本地验证：`python scripts/check_version.py --require-release` / `bash scripts/check_docs.sh` / `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/build.sh` | 全部通过；Windows PE32+ 与 Linux ELF x86-64 产物生成成功 |
| 2026-12-06 | v0.2.1 PR #6 与 main CI | PR #6 `verify` success；squash merge commit 43f97f3；main CI `verify` success |
| 2026-12-06 | v0.2.1 release workflow + Release API/下载复核 | 成功：linux tar.gz 5259543B sha256 `bbd3f733f3a3d606d262a438ab00648fdc1dbddeca0f2ae717b2a698449b205e`；windows zip 5307525B sha256 `19ec9c29b4b9de108c1ad46aece91103f07d93df0c0ee3079cbbed02a4c61061`；Linux 包含静态 ELF 与 web 三件 |
| 2026-12-06 | CR-0006 PR #8/main 验证：本地 `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/check_docs.sh` / `bash scripts/build.sh`；PR #8 verify；main CI | 本地全部通过；PR #8 `verify` success；squash merge commit 31a25ab；main CI `verify` success |
| 2026-12-06 | v0.3.0 release prep 本地验证：`python scripts/check_version.py --require-release` / `bash scripts/check_docs.sh` / `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/build.sh` | 全部通过；Windows PE32+ 与 Linux ELF x86-64 产物生成成功 |
| 2026-12-06 | v0.3.0 PR #10 与 main CI | PR #10 `verify` success；squash merge commit 5761c9e；main CI `verify` success |
| 2026-12-06 | v0.3.0 release workflow + Release API/下载复核 | 成功：annotated tag v0.3.0 解引用到 5761c9e；linux tar.gz 5261799B sha256 `6bd34d7c32718f449166229d93964c2762bf14b3678ee9e0c55f31543e97570e`；windows zip 5309925B sha256 `c2e577988e6e82b07b86e25b8534964424c0ff82896f15f582eb4ed42297cddd`；Linux 包含静态 ELF 与 web 三件 |
| 2026-12-06 | CR-0007 PR #12/main 验证：本地 `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/check_docs.sh` / `bash scripts/build.sh`；PR #12 verify；main CI | 本地全部通过；API 单测覆盖 CA PEM 校验、CRLF 归一化、受管落盘、替换/清空/删除生命周期、目录外手动文件保护与审计不回显 PEM；PR #12 `verify` success；squash merge commit 3df637b；main CI `verify` success |
| 2026-12-07 | v0.4.0 release prep 本地验证：`python scripts/check_version.py --require-release` / `bash scripts/check_docs.sh` / `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/build.sh` | 全部通过；Windows PE32+ 与 Linux ELF x86-64 产物生成成功 |
| 2026-12-07 | v0.4.0 PR #14 与 main CI | PR #14 `verify` success；squash merge commit 268206e；main CI `verify` success |
| 2026-12-07 | v0.4.0 release workflow + Release API/下载复核 | 成功：annotated tag v0.4.0 object `78b75a3` 解引用到 268206e；linux tar.gz 5273772B sha256 `b7c2ee0aa08ea690de86f8bae5f2433fb2f77e99af4d6dd005f7b5ca80788945`；windows zip 5320779B sha256 `bd014efd3c7511077324bf256453c725df6b5edaf899895bd4a80e06e2fd206e`；Linux 包含静态 ELF 与 web 三件；Windows zip 包含 exe 与 web 三件 |
| 2026-12-25 | CR-0008 PR #16/main 验证：本地 `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/check_docs.sh` / `bash scripts/build.sh` / `python scripts/check_prepush.py`；浏览器 smoke；PR #16 verify；main CI | 本地全部通过；浏览器 smoke 验证契约地址、指南生成、used+valid 状态拆分、顶部预设导航与 token 预设跳转；PR #16 `verify` success；squash merge commit 94ff469；main CI `verify` success |
| 2026-12-25 | v0.5.0 release prep 本地验证：`python scripts/check_version.py --require-release` / `bash scripts/check_docs.sh` / `go test ./...` / `go vet ./...` / `node --check web/app.js` / `bash scripts/build.sh` | 全部通过；Windows PE32+ 与 Linux ELF x86-64 产物生成成功 |
| 2026-12-25 | v0.5.0 PR #17 与 main CI | PR #17 `verify` success；squash merge commit eae6dc1；main CI `verify` success |
| 2026-12-25 | v0.5.0 release workflow + Release API/下载复核 | 成功：annotated tag v0.5.0 object `ce17aaf` 解引用到 eae6dc1；linux tar.gz 5275545B sha256 `d5dab22ad27fbe2ea70f2b3136043f504019ea3928ad1eed63dd8965fd98780e`；windows zip 5323221B sha256 `df06162e1dbe0edcd16761b4186ed78b3ff7cd6beba640bbf2d862b428aad247`；Linux 包含静态 ELF 与 web 三件；Windows zip 包含 exe 与 web 三件 |

（后续实测结果追加于此）

## 未决事项

| # | 事项 | 阻塞? |
|---|---|---|
| - | 生产部署与上线复核 | - |

## 已完成里程碑

- 2026-12-04：项目发现完成；范围/粒度/流程三项用户裁量已确认（见 DECISIONS）；文档体系建立。
- 2026-12-04：后端/前端/单测/双平台构建完成；真实 PG（阿里云 RDS 18.6）35 项联调全过，
  含零影响终检。待用户对成品验收。
- 2026-12-04：v0.1.1 发版完成：PR #1 squash 合并，开发分支已清理；release workflow 成功并生成双平台附件。
- 2026-12-05：CR-0002 worktree 并行开发治理合并入 main；任务卡、状态扫描、合并顺序与冲突治理规则生效。
- 2026-12-05：CR-0003 agent 一次性开通与反馈治理合并入 main；真实 PG 联调 61/61 通过且零影响回到基线。
- 2026-12-05：v0.2.0 发版完成：main CI 与 release workflow 均 success，双平台附件已核实。
- 2026-12-05：CR-0004 测试与构建产物治理经 PR #3 squash 合并；smoke 命名、产物生命周期与 smokeclean 生效。
- 2026-12-05：CR-0005 main 保护与治理加固经 PR #4 squash 合并；main protection、版本/License/信息权威/威胁模型/commit 与 AGENTS mutation 门禁生效。
- 2026-12-06：v0.2.1 发版完成：PR #6 squash 合并，main CI 与 release workflow 均 success，双平台附件已核实；本次为治理/发布基线发版，产品运行时代码与 v0.2.0 相同。
- 2026-12-06：CR-0006 预设级 PostgreSQL CA 根证书路径经 PR #8 squash 合并；main CI success。
- 2026-12-06：v0.3.0 发版完成：PR #10 squash 合并，main CI 与 release workflow 均 success，双平台附件已核实；CR-0006 已可用于生产部署。
- 2026-12-06：CR-0007 WebUI CA PEM 上传经 PR #12 squash 合并；main CI success。
- 2026-12-07：v0.4.0 发版完成：PR #14 squash 合并，main CI 与 release workflow 均 success，双平台附件已核实；CR-0007 已可用于生产部署。
- 2026-12-25：CR-0008 Agent WebUI 契约入口、使用指南、token 状态拆分与预设导航经 PR #16 squash 合并；main CI success。
- 2026-12-25：v0.5.0 发版完成：PR #17 squash 合并，main CI 与 release workflow 均 success，双平台附件已核实；CR-0008 已可用于生产部署。
