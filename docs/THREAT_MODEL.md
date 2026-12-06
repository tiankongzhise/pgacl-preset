# THREAT_MODEL — pgacl-preset

本文集中定义安全资产、信任边界与泄漏响应。产品权限模型细节见 `ARCHITECTURE.md`；本文不替代 PG 操作红线。

## 1. 资产

| 资产 | 位置/形态 | 影响 |
|---|---|---|
| PG 超管密码 | Windows 凭据管理器/部署环境；AES-GCM 后入 SQLite | 泄漏可控制 PG 实例 |
| 项目账号密码 | AES-GCM 后入 SQLite | 泄漏可访问对应项目库 |
| PEM 密钥 | `pgacl.pem` 或 `PGACL_KEY_PATH` | 与 SQLite 同时泄漏可解密密码 |
| SQLite 账本 | `pgacl.db` / smoke 账本 | 含项目、账号、审计、token hash |
| agent token | 明文只创建时展示；SQLite 只存 SHA-256 hash | 泄漏可在有效期内 provisioning/feedback |
| PG CA 根证书路径/文件 | preset `sslrootcert` 与服务器 PEM 文件 | 被篡改可使 verify-ca/verify-full 信任错误服务器 |
| GitHub token | Windows 凭据管理器 `github-tk` | 泄漏可操作 GitHub 仓库/API |
| 审计/日志 | SQLite/运行日志 | 可泄露主机、项目、账号命名等元数据 |

## 2. 信任边界

1. 浏览器/HTTP 客户端 ↔ 本工具 API。
2. 本工具 ↔ SQLite/PEM 本地文件系统。
3. 本工具 ↔ PostgreSQL maintenance/project database。
4. 开发机 ↔ GitHub SSH/API。
5. agent 调用者 ↔ 公开 contract/provisioning/feedback endpoint。

## 3. 关键威胁与控制

| 威胁 | 控制 |
|---|---|
| 密码入库明文泄漏 | AES-256-GCM；PEM 不入库；列表不回显 preset 密码 |
| PEM+SQLite 同时泄漏 | 文件权限/部署目录保护；备份按秘密处理；`.gitignore` 与 checker 禁止入库 |
| 误删非本工具 PG 对象 | SQLite 登记 + 预设前缀 + pgadmin 边界校验 |
| agent token 被暴力猜测/复用 | 高熵 token、hash 存储、10-120 分钟有效期、一次性 provisioning、吊销、限流、审计 |
| Web/API 泄漏内部连接信息 | 公开 contract 不泄露 preset/host/密码；provisioning 成功只返回申请账号 |
| CA 根证书被替换 | 上传 PEM 须经 X.509 解析、1 MiB 限制且服务端随机命名写入受管 ca/（默认 0700/0600，运行用户独占）；手动路径禁止指向受管目录；preset 路径仅管理员 API/UI 可改；审计记录上传/清除但不记录 PEM 内容；agent contract 不暴露服务器本地路径 |
| GitHub token 写入 remote/日志 | SSH-first remote；token 只允许 API 内存使用，不入仓不打印 |
| 测试对象误当生产数据 | smoke 对象强制 `pgacl_smoke_pgtest` 标识；账本先清理再删沙箱 |

## 4. 泄漏响应

1. 立即停止相关服务或吊销受影响 token/凭据。
2. PG 凭据泄漏：轮换超管/项目账号密码，审查审计日志和 PG 登录/对象变化。
3. PEM+SQLite 泄漏：视为全部已存密码泄漏，逐个轮换。
4. GitHub token 泄漏：撤销 token，检查仓库、branch protection、release、Actions 历史。
5. 复盘必须写入 DECISIONS 或 CR；不得在仓库记录泄漏的秘密值。

## 5. 明确非目标

- 不提供多租户隔离、SSO、细粒度管理员 RBAC。
- 不承诺公网裸 HTTP 安全；生产应使用反向代理 TLS 或受信内网。
- 不托管/修复 PostgreSQL 实例本身的安全配置。
