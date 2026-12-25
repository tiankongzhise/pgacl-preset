# ARCHITECTURE — pgacl-preset

版本：v1（2026-12-04）

## 1. 模块边界

```
cmd/pgacl-preset/main.go   入口：配置加载、密钥初始化、DB 初始化、HTTP 服务启动
internal/config            环境变量配置（PGACL_*）
internal/keymgr            PEM 密钥加载/生成/环境变量持久化
internal/secrets           AES-256-GCM 加解密（v1:<base64(nonce+cipher)>）
internal/store             SQLite 存取（modernc.org/sqlite），schema 迁移
internal/auth              登录校验（bcrypt）、会话（内存 map + cookie）
internal/pgadmin           PG 授权引擎：项目/账号/授权的全部 SQL 操作，含边界校验
internal/api               HTTP handlers + JSON + 鉴权中间件 + 静态文件
web/                       index.html / app.js / style.css（不进二进制）
tooling/pgtest             真实 PG 联调驱动（不进产品）
tooling/smokeclean         smoke 账本检查与 PG 清理工具（不进产品）
tooling/ghsetup            GitHub API 辅助工具（不进产品）
tooling/ghprotect          GitHub main branch protection 核验/应用工具（不进产品）
tooling/wincredread        开发期一次性工具：读 Windows 凭据管理器（不进产品）
```

依赖方向：main → api → {auth, store, pgadmin, secrets}；pgadmin 不依赖 api。
依赖注入：`api.Server` 持有 `store.Store`、`pgadmin.Client` 工厂、`secrets.Cipher`、`auth.Sessions`。

## 2. 配置（环境变量）

| 变量 | 默认 | 说明 |
|---|---|---|
| `PGACL_KEY_PATH` | `<exe目录>/pgacl.pem` | PEM 密钥位置；缺失时自动生成并设置 |
| `PGACL_ADDR` | `:8080` | 监听地址 |
| `PGACL_DB_PATH` | `<exe目录>/pgacl.db` | SQLite 路径 |
| `PGACL_WEB_DIR` | `<exe目录>/web`，缺则 `./web` | 前端目录 |
| `PGACL_CA_DIR` | `<exe目录>/ca`（启动时归一化为绝对路径） | WebUI 上传 CA PEM 的受管目录；服务端随机命名、原子落盘，禁止手工放入/改写 |
| `PGACL_ADMIN_USER` | `admin` | 管理员用户名（仅首次建号用） |
| `PGACL_ADMIN_PASSWORD` | — | 设置则启动时创建/重置管理员密码 |

## 3. 数据模型（SQLite）

```sql
users(id, username UNIQUE, password_hash, created_at)
presets(id, name UNIQUE, host, port, superuser, password_enc,
        maintenance_db DEFAULT 'postgres', sslmode DEFAULT 'prefer',
        sslrootcert DEFAULT '', db_prefix DEFAULT 'pgacl_', created_at, updated_at)
projects(id, preset_id FK, name, db_name, status,   -- status: active/deleted/error
         created_at, updated_at, UNIQUE(preset_id, db_name))
accounts(id, project_id FK, username, kind,          -- kind: admin/readonly/custom
         label, password_enc, created_at, UNIQUE(project_id, username))
table_grants(id, account_id FK, schema_name DEFAULT 'public', table_name,
             can_select, can_insert, can_update, can_delete,   -- 0/1
             UNIQUE(account_id, schema_name, table_name))
default_grants(account_id PK FK, can_select, can_insert, can_update, can_delete)
audit_log(id, at, actor, action, detail)
```

- 密码全部 `password_enc`（AES-256-GCM，可逆——管理员需在 UI 查看/分发给项目使用者）。
- 登录密码 bcrypt 不可逆。
- 迁移策略：`store.migrations` 有序 SQL 数组 + `schema_migrations(version)` 表，启动时幂等执行。


### 3.1 Agent token 与 feedback（CR-0003）

```sql
agent_tokens(id, preset_id, preset_name, token_hash UNIQUE, project_name, note,
             created_by, expires_at, used_at, revoked_at, created_at)
agent_feedback(id, token_id REFERENCES agent_tokens(id), requester,
               missing_capability, need, context, status,
               resolution_reason, resolved_by, resolved_at, created_at)
```

- token 明文形如 `pgacl_at_` + 32 字节随机值 base64url；只保存 SHA-256 hex。明文只在创建响应展示一次。
- `used_at` 通过单条条件 UPDATE 原子写入，保证同一 token 并发 provisioning 只能成功消费一次。
- 管理员 token API 保留兼容聚合 `status`（`active`/`used`/`expired`/`revoked`），并追加两个独立维度：`usage_status`（`unused`/`used`，只表示 provisioning 是否消费）与 `validity_status`（`valid`/`expired`/`revoked`，只表示 token 自身是否未过期且未吊销；revoked 优先于 expired）。
- `preset_id` 故意不做硬 FK；创建时快照 `preset_name`，preset 删除由应用层阻止 active token 存在。
- feedback 状态机：`pending` → `valid` / `rejected`；rejected 必须带 `resolution_reason`（最长 500 字）。

## 4. PG 授权引擎（核心，正向授权）

### 4.1 命名与边界

- `db_name = <preset.db_prefix><project_name>`，project_name 校验 `^[a-z][a-z0-9_]{1,40}$`，
  且 db_name 总长 ≤ 50（留角色后缀余量，PG 标识符上限 63）。
- 角色：admin=`<db>_admin`，readonly=`<db>_ro`，custom=`<db>_<label>`。
- **每次 PG 变更操作前**：`pgadmin` 校验目标库/角色名以该预设前缀开头 **且** 在 SQLite 有记录，
  否则拒绝（`ErrBoundary`）。这是红线，不可绕过。

### 4.2 建项目 SQL 序列

连接 maintenance 库（超管）：

```sql
-- 1. 建角色（密码经 pq.QuoteLiteral）
CREATE ROLE "<db>_admin" LOGIN PASSWORD '...';
CREATE ROLE "<db>_ro"    LOGIN PASSWORD '...';
-- 2. 建库，owner=admin
CREATE DATABASE "<db>" OWNER "<db>_admin>";
-- 3. 库级收口（在 maintenance 连接执行）
REVOKE ALL ON DATABASE "<db>" FROM PUBLIC;
GRANT CONNECT ON DATABASE "<db>" TO "<db>_admin>";   -- owner 本就有，显式无害
GRANT CONNECT ON DATABASE "<db>" TO "<db>_ro";
```

连到**新项目库**（超管）：

```sql
REVOKE ALL ON SCHEMA public FROM PUBLIC;
GRANT CREATE, USAGE ON SCHEMA public TO "<db>_admin>";
GRANT USAGE ON SCHEMA public TO "<db>_ro";
GRANT SELECT ON ALL TABLES IN SCHEMA public TO "<db>_ro";
ALTER DEFAULT PRIVILEGES FOR ROLE "<db>_admin" IN SCHEMA public
  GRANT SELECT ON TABLES TO "<db>_ro";
```

失败回滚：按逆序 DROP（IF EXISTS，尽力而为，记 audit_log），projects 行落 status=error。

### 4.3 自定义账号授权重放（ApplyGrants）

```
GRANT CONNECT ON DATABASE <db> TO <role>            -- 幂等
连项目库：
REVOKE ALL PRIVILEGES ON ALL TABLES IN SCHEMA public FROM <role>;
REVOKE ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA public FROM <role>;
ALTER DEFAULT PRIVILEGES FOR ROLE <admin> IN SCHEMA public REVOKE ALL ON TABLES FROM <role>;
ALTER DEFAULT PRIVILEGES FOR ROLE <admin> IN SCHEMA public REVOKE ALL ON SEQUENCES FROM <role>;
-- 然后按 table_grants 逐表：
GRANT <SELECT/INSERT/UPDATE/DELETE 子集> ON TABLE "<t>" TO <role>;
-- 若含 INSERT/UPDATE/DELETE 任一：对该表关联序列 GRANT USAGE, SELECT
--   （关联序列查 pg_get_serial_sequence / 简化：对 public 全部序列中 owned by 该表列的）
-- 按 default_grants 重放未来表默认权限（TABLES + SEQUENCES）
```

序列判定简化策略：对每张写授权表 `t`，用 `pg_get_serial_sequence('public.t', col)` 扫其全部列；
无自增列则无操作。纯手写无序列的写表不受影响。

### 4.4 删项目

```
SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='<db>' AND pid<>pg_backend_pid();
DROP DATABASE IF EXISTS "<db>";            -- PG13+ 追加 WITH (FORCE) 失败时回退无 FORCE
DROP ROLE IF EXISTS "<db>_ro"; DROP ROLE IF EXISTS 各 custom; DROP ROLE IF EXISTS "<db>_admin";
```
全程 IF EXISTS 幂等；SQLite 标记 status=deleted。

### 4.5 显式不做

不改 template1/postgres 库、不改实例参数、不碰任何不带前缀对象、
不扫描/导入/管理既有数据库（UI 只列 SQLite 项目，库是否存在用「刷新状态」单向查询标注）。

### 4.6 隔离边界分析（2026-12-04 联调实证，PostgreSQL 18.6 阿里云 RDS）

**项目库方向（完全锁死，已验证）**：任何非项目角色无法 CONNECT 项目库
（REVOKE ALL ON DATABASE FROM PUBLIC 生效），库内 public schema 无 PUBLIC 授权，
ACL 实测 `{pg_database_owner=UC/…, <db>_admin=UC/…, <db>_ro=U/…}`——纯显式授权。

**项目角色出向（存在 PG 语义级天花板）**：PostgreSQL 无 DENY 语义，所有角色不可撤销地
属于 PUBLIC；实例上其他数据库若自身给了 PUBLIC CONNECT（实例默认），本工具的项目角色
就能"连接"那些库。收回该能力必须修改那些数据库的 ACL——正是红线禁止的行为，因此
**物理上无法做到更强**。可达成的隔离（已验证）：

- PG15+ 的库中 public schema 不允许 PUBLIC CREATE → 项目角色在 postgres 等库无法建对象
  （`has_schema_privilege('public','CREATE')` 实测 false）；
- 项目角色无实例级授权，无法读 pg_authid 等敏感目录（实测拒绝）；
- 其他库中的用户表除非显式授权给 PUBLIC（现代 PG 默认不授），否则项目角色不可见。

**残余风险声明**：若实例上存在按旧式授权（public schema 对 PUBLIC 开放 CREATE）的库，
项目角色理论上可在其中建表——这是该库自身的既有配置问题，本工具无权修复，也不因之
引入新风险（任何登录角色本来就面临同样暴露）。这也是「依赖 pub 的项目不应由本工具管理」
的镜像边界。

### 4.7 元数据可见性（「能不能让账号看不到表」的准确答案，2026-12-04 用户问答）

- **数据访问层（完全有效，已实现）**：授权矩阵控制下，未授权表的 SELECT/INSERT/UPDATE/DELETE
  全部被硬拒绝（联调实证 42501）。「A 能用表 1/2/3、B 只能用表 3」在此层 100% 成立。
- **元数据层（部分可见，PG 设计如此）**：
  - `information_schema` 按 SQL 标准只显示当前角色持有任一权限的对象——B 在其中只看到表 3；
  - `pg_catalog`（psql `\dt`、Navicat/pgAdmin 对象树多走此路）设计上全库可读，
    **PostgreSQL 不支持按用户隐藏对象名**；B 仍能枚举表名/列名（但读不到数据）。
    收回 pg_catalog 读权限会破坏全部驱动/ORM 且影响库内所有用户，任何正常工具都不这么做。
- **需要彻底互不可见时的正解**：拆独立数据库。本工具「一个项目一个库」+ CONNECT 收口
  正好提供这一最强隔离——库外角色连表名都无从枚举。schema 级 USAGE 收口是库内的次优
  粗粒度方案（v1 不做，见 PRD 非目标）。

## 5. 加密与密钥

- PEM：block type `PGACL AES256 KEY`，bytes=32 原始密钥字节，文件权限 0600。
- 密文格式：`v1:` + base64(nonce‖ciphertext)，nonce 12B 随机。
- 启动流程：env 有值且文件存在 → 加载；否则检查默认路径存在 → 加载并 os.Setenv；
  否则生成 → 写默认路径 → os.Setenv → Windows `setx PGACL_KEY_PATH <path>`（失败仅警告）。
  **密钥永不打印、永不入仓。**

## 6. HTTP API

统一 JSON；鉴权中间件校验 cookie；错误 `{error}`。

| 端点 | 说明 |
|---|---|
| POST /api/login | {username,password} → Set-Cookie；错误 401 |
| POST /api/logout, GET /api/me | 会话管理 |
| POST /api/change-password | {old_password,new_password} |
| GET/POST /api/presets | 列表不回显密码；POST 创建 |
| GET/PUT/DELETE /api/presets/{id} | PUT 密码留空=不变；`sslrootcert` 可回显（CA 公钥路径，不是密码）；创建/更新可附带只写 `sslrootcert_pem`（≤1 MiB，服务端 PEM/X.509 校验后写入受管 ca/ 并自动设置路径，响应不回显内容）；清空路径/替换上传/DELETE 会清理对应受管文件；DELETE 要求无 active 项目且无 active agent token |
| POST /api/presets/{id}/test | 实测连接，返回 PG 版本或错误 |
| GET/POST /api/presets/{id}/projects | GET 含库存在性标注 |
| GET/DELETE /api/projects/{id} | 详情含账号（解密密码）/DELETE 幂等 |
| POST /api/projects/{id}/refresh-grants | 全账号授权重放 |
| GET /api/projects/{id}/tables | 实时查 public 表+列 |
| POST /api/projects/{id}/accounts | {label} → custom 账号+随机密码 |
| DELETE /api/accounts/{id} | custom 限定；admin/readonly 不可单独删 |
| POST /api/accounts/{id}/reset-password | ALTER ROLE PASSWORD + 更新库 |
| GET/PUT /api/accounts/{id}/grants | custom 的矩阵读写 |
| GET/POST /api/agent-tokens | 管理员 token 列表/创建；创建响应唯一一次含明文；列表/创建响应含独立 `usage_status` 与 `validity_status`，并保留兼容聚合 `status` |
| POST /api/agent-tokens/{id}/revoke | 吊销未使用且仍有效的 token（兼容聚合状态为 active） |
| GET /api/agent/contract | 公开 machine-readable contract；不泄露内部状态 |
| POST /api/agent/provision | Bearer token 一次性创建项目；成功返回本次申请账号凭据 |
| POST /api/agent/feedback | Bearer token 提交能力缺口；active/used 可提交，不消耗 token |
| GET /api/agent-feedback | 管理员查看 feedback |
| PUT /api/agent-feedback/{id}/status | 标记 valid/rejected；rejected 必填理由 |


### 6.1 Agent provisioning 边界

- 公开端点不使用管理员 cookie；`provision`/`feedback` 使用 `Authorization: Bearer <token>`。
- token 只授权创建绑定 preset 下的一个新项目；不能查询/修改/删除既有项目，不能管理 preset，不能登录 WebUI。
- provisioning 先完成请求格式、项目名、access_request、preset 可用性校验，再原子消费 token；消费后 PG 失败也不复原。
- 项目创建核心与 WebUI 创建复用同一 `createProjectCore`，保持库/角色命名和正向授权序列一致。
- custom account provisioning 失败时对新项目做尽力清理并记录审计；不谎称成功。
- 认证失败按 `RemoteAddr` 做每 IP 10 次/分钟内存限流，不信任 `X-Forwarded-For`；日志与审计不记录 token 或密码。

静态：`/` → web/index.html，`/app.js`、`/style.css` 直出。


## 7. 错误处理与日志

- 分层错误：store/pgadmin 返回带上下文 `fmt.Errorf("...: %w")`；api 层映射 4xx/5xx，文案中文。
- 边界违例 `ErrBoundary` → 500 + 明确日志（属 bug 或攻击，不该发生）。
- 日志：标准 `log/slog`，JSON 到 stderr；PG 密码、密钥、token 永不入日志（连接串用脱敏副本）。

## 8. 部署

- Windows 测试：`pgacl-preset.exe` + `web/` + 运行时生成 `pgacl.pem`/`pgacl.db` 同目录。
- Linux 生产：同名布局；建议 systemd unit + 反向代理 TLS。秘密备份=`pgacl.db` + `pgacl.pem` 两件；WebUI 上传的 CA 在 `<exe目录>/ca`，非秘密，可重传或随目录一并备份以减少恢复步骤。
- 升级：替换二进制即可，schema 迁移启动时自动幂等执行。
