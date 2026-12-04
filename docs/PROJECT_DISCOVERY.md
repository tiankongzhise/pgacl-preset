# PROJECT_DISCOVERY — pgacl-preset

记录日期：2026-12-04（首次建项）

## 1. 需求来源与目标（事实，置信度=高，来源：用户首轮需求描述）

用户原话要点：

1. 预设一组 PostgreSQL 超级权限（连接凭据），用户登录后选择使用哪一组预设。
2. 「一个项目 = 一个数据库」；创建时可生成管理员账号、只读账号，并可设置库下哪些表可写/可读。
3. **正向授权**：只授权对应数据库权限，不依赖 PG public 授权体系。
4. 工具初始化不变更 PG 默认设置；只对新增的每个项目库单独移除 pub、单独设置权限。
   supabase 等依赖 public 体系的项目不应通过本工具建库；本工具也不管理非本工具生成的数据库。
5. 本工具生成的数据库带前缀，便于识别管理。
6. Go 后端 + 简单 HTML+JS UI；前端文件不打包进二进制，同目录部署即可。
7. 超管预设加密存本地 SQLite；加密密钥来自环境变量（值为 PEM 文件位置）；
   启动缺配置时自动生成密钥存到二进制同目录 `.pem`，并设置环境变量。
8. 开发环境 Windows 需编译 Windows 版测试；生产 Linux 需编译 Linux 二进制。需要登录鉴权，无需多租户。
9. Git 远端 `https://github.com/tiankongzhise/pgacl-preset`，SSH 推送（本地有别名），
   Windows 凭据管理器 `github-tk` 有 token 可用于 HTTPS API（issue/PR/merge）。
10. PG 超管凭据在 Windows 凭据管理器 `aliyun_mysql`（用户名=数据库地址，密码=连接密码）。
11. 红线：只能修改本工具创建的数据库和账号，禁止此外的任何数据库操作。

## 2. 用户确认的裁量决策（事实，置信度=高，2026-12-04 问答）

| 问题 | 用户选择 |
|---|---|
| 设计审核流程 | 直接实现，成品验收（跳过线框/高保真/Demo 三道设计门） |
| 表权限粒度 | 细分 SELECT / INSERT / UPDATE / DELETE 四个独立权限 |
| 默认账号 | 创建项目自动生成管理员+只读账号；自定义账号按需添加 |

## 3. 环境事实（置信度=高，2026-12-04 实测）

- 工作目录 `E:\github\pgacl-preset`，初始为空，无 Git 历史。
- Go 1.27.1 windows/amd64、git 2.56.1 已安装。
- `~/.ssh/config` 存在别名 `github-tk`（HostName github.com，IdentityFile id_ed25519）→ SSH 远端可用 `git@github-tk:...`。
- Windows 凭据管理器存在 `github-tk`（generic）与 `aliyun_mysql`、`aliyun-pgsql` 条目；
  `aliyun-pgsql` 用户名为 `pgm-7xv60ghf6a968481lo.pg.cn-guangzhou.rds.aliyuncs.com`（阿里云 RDS PG 实例地址，非秘密）。
- git 全局身份为 `russell-helen <…icloud.com>`；用户在 tiankongzhise 账号仓库的惯例本地身份为
  `notebook <tiankongzhise@163.com>`（证据：E:\github\china-division-codes 等仓库 `.git/config` 与 log）。
- 用户既有项目 commit 惯例：中文正文、结构化（为什么/变更/边界/验证），无 AI 署名。
  （证据：ai-price-calculate、china-division-codes 等仓库 git log）

## 4. 技术判断

| 项 | 判断 | 理由 | 置信度 |
|---|---|---|---|
| 语言/运行时 | Go 1.27（事实） | 用户指定；单二进制交叉编译友好 | 高 |
| SQLite 驱动 | `modernc.org/sqlite`（建议→已批准 D-0002） | 纯 Go，无 CGO，Windows→Linux 交叉编译零障碍；mattn/go-sqlite3 需 CGO 不可交叉 | 高 |
| PG 驱动 | `github.com/lib/pq`（建议→已批准 D-0002） | 稳定成熟；导出 `QuoteIdentifier`/`QuoteLiteral`，DDL 防注入直接可用；pgx 不导出 literal quoting | 高 |
| Web 框架 | 标准库 `net/http`（Go 1.22+ 路由增强）（建议→已批准 D-0002） | 接口少（~15 个端点），无中间件生态需求；减依赖 | 中 |
| 前端 | 单页 vanilla HTML+JS+CSS，hash 路由（事实，用户指定简单 UI） | 无构建链，直接编辑同目录文件 | 高 |
| 密码散列 | `golang.org/x/crypto/bcrypt` | 登录密码；事实标准 | 高 |
| 可逆加密 | AES-256-GCM + 随机 nonce，密钥 32B 存 PEM armor（建议→已批准 D-0003） | 项目账号密码需可逆（要在 UI 展示给管理员）；GCM 带完整性校验 | 高 |
| 会话 | 内存 session map + HttpOnly cookie，24h 过期（建议→已批准 D-0003） | 单租户单管理员，重启重登录可接受 | 中 |

## 5. PG 授权模型关键事实（调研推断，置信度=高）

- PG15+：`public` schema 归 `pg_database_owner`，PUBLIC 不再有 CREATE；PG<15：PUBLIC 默认有 CREATE+USAGE。
  → 版本无关做法：每个项目库内显式 `REVOKE ALL ON SCHEMA public FROM PUBLIC` + 对项目角色显式 `GRANT`。
- `ALTER DEFAULT PRIVILEGES FOR ROLE <建表角色>` 才能覆盖管理员未来新建的表——必须指定 FOR ROLE 为项目管理员账号。
- 写权限（INSERT/UPDATE）遇自增主键需序列 `USAGE`；授权写表时须连带序列授权。
- `DROP DATABASE` 在 PG13+ 支持 `WITH (FORCE)` 强制断开连接；低版本需先 `pg_terminate_backend`。
- DDL 不支持参数化占位符，标识符/字面值必须经 `pq.QuoteIdentifier`/`pq.QuoteLiteral` 处理。

## 6. 风险与未决项

| 风险 | 缓解 |
|---|---|
| 阿里云 RDS PG 的「超管」实为高权限账号（非真 superuser），部分操作受限 | 联调阶段实测验证 CREATE ROLE/CREATE DATABASE/ALTER DEFAULT PRIVILEGES 可用性 |
| 跨库操作无事务，建项目中途失败会留半成品 | pgadmin 层实现 best-effort 逆序回滚 + projects.status 标记 error |
| PEM 密钥丢失 → 已存密码全部不可解密 | 文档明确备份责任；密钥文件权限 0600 |
| 用户手工在 PG 侧改动本工具创建的对象导致状态漂移 | 提供"刷新授权"重新收敛；删除项目用 IF EXISTS 幂等 |

未决项：无阻塞项。RDS 账号实际权限边界待联调确认（不阻塞编码）。

## 7. 不适用项与理由

- 线框/高保真/Demo 三道设计门：**用户明确批准跳过**（2026-12-04 问答），理由=简单内部工具、页面少。
- 多租户/多用户体系：用户明确排除。
- CI/CD：仓库规模小，暂无 GitHub Actions；如未来添加需走 CR。
