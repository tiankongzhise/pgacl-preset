# PRD — pgacl-preset

版本：v1 初稿（2026-12-04，随首次实现批准）

## 1. 用户与范围

- 用户：单管理员（工具部署者本人），无多租户。
- 目标：自助式 PostgreSQL 项目数据库开通与权限管理。
- 核心主张：**一个项目 = 一个数据库**；正向授权；本工具只管理自己创建的资源。

## 2. 核心流程

### 2.1 首次启动

1. 启动二进制，检查 `PGACL_KEY_PATH`：未设置或文件不存在 → 生成 32 字节密钥写入
   `<二进制目录>/pgacl.pem`（0600），进程内 `os.Setenv` + Windows 下 `setx` 持久化（尽力而为），
   日志提示。此后加解密正常进行。
2. 初始化 SQLite（`<二进制目录>/pgacl.db`）。无管理员用户时：
   - 环境变量 `PGACL_ADMIN_PASSWORD` 有值 → 用之创建/重置；
   - 否则生成随机密码，**仅在控制台打印一次**（不写文件），提示尽快登录修改。
3. 每次启动时若 `PGACL_ADMIN_PASSWORD` 已设置，均视为重置请求（便于遗忘密码恢复），处理完毕不影响后续运行。

### 2.2 登录

- 单用户登录页；bcrypt 校验；成功发 HttpOnly cookie（24h）。
- 管理端 `/api/*`（除 `/api/login` 与公开 agent 契约端点）需管理员 cookie；agent provisioning/feedback 使用一次性 Bearer token。

### 2.3 预设管理（超管连接组）

字段：名称、host、port（默认 5432）、超管用户名、密码（加密存储，保存后不回显）、
maintenance 库（默认 postgres）、sslmode（disable/prefer/require/verify-ca/verify-full，默认 prefer）、
CA 根证书（可选，供 pgacl 服务器到 PG 的管理连接在 verify-ca/verify-full 时验证服务器证书；WebUI 可直接选择 PEM 文件随预设一步上传，服务端校验后保存到受管 `ca/` 目录并自动配置路径；高级场景仍可手工填写服务器绝对路径）、
数据库前缀（默认 `pgacl_`）。
操作：增删改查 + 「测试连接」。
删除预设的前置条件：其下无 active 项目，且无 active agent token（used/expired/revoked 历史记录不阻断）。

### 2.4 项目生命周期

1. 创建：选预设 + 输入项目名（`^[a-z][a-z0-9_]{1,40}$`）→ db 名 = `<前缀><项目名>`。
   自动创建：admin 账号（`<db>_admin`）、readonly 账号（`<db>_ro`），随机密码，加密存储，UI 可查看。
   SQL 序列见 ARCHITECTURE §4。
2. 详情页：连接信息展示（host/port/db/user/password 可复制）、账号列表、表列表、授权管理。
3. 删除项目：terminate 连接 → DROP DATABASE（FORCE 可用则用）→ DROP 全部本工具创建的角色
   → SQLite 标记删除。全部幂等（IF EXISTS）。
4. 刷新授权：对项目内全部账号按 SQLite 中的授权配置重新收敛（管理员在库外建新表后使用）。

### 2.5 自定义账号与表级授权

- 添加自定义账号：输入标识（label，`^[a-z][a-z0-9_]{0,30}$`）→ 角色名 `<db>_<label>`，随机密码。
- 权限矩阵：行 = public schema 下的表（实时从 PG 查询），列 = SELECT/INSERT/UPDATE/DELETE。
- 另有一行「未来新表默认权限」（ALTER DEFAULT PRIVILEGES），同样四列。
- 保存 → 后端全量重放该账号授权（先 REVOKE ALL 再按配置 GRANT），保证收敛。
- 矩阵编辑态与已保存态明确区分：任何未保存修改显示显著警告；存在未保存修改时切换账号标签页需确认，确认切换则丢弃未保存修改。
- 写权限（INSERT/UPDATE/DELETE 任一）自动连带相关序列 USAGE+SELECT。
- 操作：重置密码、删除账号（DROP ROLE 前 REVOKE 收尾）。

### 2.6 Agent 一次性开通与能力反馈

- 管理员在 WebUI「Agent」页创建一次性 access token：绑定 preset，有效期 10–120 分钟，可选固定项目名与备注；明文只展示一次，SQLite 只保存 SHA-256 hash。
- WebUI「Agent」页展示当前访问 origin 下的完整公开契约地址 `<origin>/api/agent/contract` 并提供复制；agent 可无需登录查询该地址获取机器可读契约；契约只描述调用方式与能力，不泄露 preset、host、项目或 token 状态。
- token 创建成功弹窗提供「生成 agent 使用指南」：生成可复制给 agent 的完整文字，包含契约地址、明文 token、provisioning/feedback 调用方式、一次性语义与安全提醒；指南只存在于该次弹窗/剪贴板，服务端不保存。
- agent 按契约调用 `POST /api/agent/provision`：可申请 admin、readonly 和最多 5 个自定义账号；自定义账号只支持未来由项目管理员在 public schema 创建的新表默认权限，不支持既有表授权。
- token 通过请求校验后第一次 provisioning 即原子消费；即使后续 PG provisioning 失败也不复原。成功响应只返回本次申请账号的用户名/密码和连接信息。
- agent 可用 active 或已用于 provisioning 但未过期/未吊销的 token 调用 `POST /api/agent/feedback` 提交能力缺口；feedback 不消耗 token。
- WebUI「Agent」页把 token 的「使用状态」（unused/used）与「有效状态」（valid/expired/revoked）分开展示，并支持吊销未使用且仍有效的 token；token 行内预设名可跳转对应预设详情页；展示 feedback，管理员可标记 `valid` 或 `rejected`，拒绝必须填写最长 500 字理由。

## 3. 页面清单（前端 hash 路由）

| 路由 | 页面 | 状态要求 |
|---|---|---|
| `#/login` | 登录 | 未登录唯一可访问 |
| `#/presets` | 预设列表 + 新建/编辑弹窗 | 空态引导；密码字段编辑时留空=不变 |
| `#/presets/:id` | 预设详情（连接信息+项目列表+新建项目） | 测试连接结果显示 |
| `#/projects/:id` | 项目详情（账号/表/授权矩阵） | 加载/空/错误态 |
| `#/agent` | Agent token 与 feedback 管理 | 显示公开契约地址；token 明文创建后仅展示一次并可生成使用指南；使用/有效状态分列；rejected 必填理由 |

## 4. API 概览（详见 ARCHITECTURE §6）

```
POST /api/login | POST /api/logout | GET /api/me
GET/POST /api/presets | GET/PUT/DELETE /api/presets/{id} | POST /api/presets/{id}/test
GET/POST /api/presets/{id}/projects
GET/DELETE /api/projects/{id} | POST /api/projects/{id}/refresh-grants
GET /api/projects/{id}/tables
POST /api/projects/{id}/accounts
DELETE /api/accounts/{id} | POST /api/accounts/{id}/reset-password
GET/PUT /api/accounts/{id}/grants
POST /api/change-password
GET/POST /api/agent-tokens | POST /api/agent-tokens/{id}/revoke
GET /api/agent/contract
POST /api/agent/provision | POST /api/agent/feedback
GET /api/agent-feedback | PUT /api/agent-feedback/{id}/status
```

错误统一 `{ "error": "中文描述" }` + 合适 HTTP 状态码。

## 5. 非目标（v1 明确不做）

- 多租户、多管理员、审计 UI（audit_log 仅落库）。
- 非 public schema 的授权管理（边界与演进路径见 §5.1）；列级权限；行级安全。
- 非本工具创建的数据库/角色的发现、导入或管理。
- 前端打包进二进制；HTTPS 终止（部署建议反向代理，见 DEVELOPMENT）。
- 数据库备份/迁移工具。

### 5.1 schema 支持边界（v1 仅 public schema）

**授权范围**：v1 的全部授权能力仅限各项目库的 `public` schema——授权矩阵只列出
public 表；`_ro` 的只读覆盖、自定义账号的 schema USAGE 与表级授权、未来表默认权限
（ALTER DEFAULT PRIVILEGES）均只作用于 public。

**部署约束**：由本工具管理的项目，其应用应将表建于 `public` schema。使用非 public
schema 的应用不受本工具保护：其表不出现在授权矩阵中，`_ro` 与自定义账号对其不可达
（`_admin` 作为库 owner 不受影响，应用自身功能不受限，受限的是本工具发放的只读/
自定义账号）。

**演进路径**：若未来业务扩展到需要完整 schema 支持（非 public schema 的表可见性与
授权管理），属于对已批准基线的实质变更，须先建立 CR 经批准后作完整迭代——数据模型、
授权引擎、矩阵 UI、测试用例联动改造，不做局部补丁式支持。设计已预留扩展位：
`table_grants.schema_name` 列存在且授权引擎 SQL 按 schema 参数化，当前由硬校验
限定仅放行 public。

## 6. 验收标准（可验证）

1. Windows 下 `pgacl-preset.exe` 启动自动生成 PEM 与 SQLite，控制台打印初始管理员密码。
2. 登录后可创建预设并测试连接成功（真实阿里云 RDS）。
3. 创建项目后：数据库带前缀存在；`_admin` 可连可建表；`_ro` 可连、可读 admin 建的表、
   不可写、**无法连接其他数据库**、在其他库无任何新权限。
4. 自定义账号按矩阵授权精确生效：四个权限独立验证；未授权表不可访问；写授权表自增插入成功。
5. PG 实例的 template1/postgres 库、其他既有数据库与角色在整个过程中零变更（联调前后对比核查）。
6. 删除项目后其库与角色全部消失，其他对象不受影响。
7. Linux amd64 二进制交叉编译成功（`file` 验证 ELF）。
8. 预设表单可一步上传合法 CA PEM；非法 PEM/私钥/坏 X.509/超大文件被拒绝；替换、清空或删除预设时旧受管 CA 文件按生命周期清理，受管目录外手动文件不受影响。
9. Agent：公开契约无需登录且不泄露内部状态；WebUI 可显示/复制完整契约地址；token 创建后可生成含契约地址与 token 的使用指南；token 只存 hash、10–120 分钟边界生效、一次性并发消费；revoke/expire/reuse 错误语义正确；feedback 可落库并可在 WebUI/API 标记 valid/rejected（rejected 必填理由）。
10. Agent WebUI：token 使用状态与有效状态分列，used 不表示 token 已失效；顶部导航可从 Agent 返回超管预设列表，token 行内预设名可跳转对应预设详情页。
