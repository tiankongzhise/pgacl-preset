# TEST_PLAN — pgacl-preset

## 1. 单元测试（`go test ./...`）

| 包 | 用例 |
|---|---|
| secrets | 加解密 roundtrip；错误密钥解密失败；篡改密文解密失败（GCM） |
| keymgr | 生成 PEM 可重载、权限位、内容 32 字节；已存在时不覆盖 |
| store | migration 幂等（连跑两次）；preset/project/account/grant CRUD；唯一约束 |
| pgadmin | 项目名/前缀校验拒绝非法输入；边界校验拒绝无前缀对象；授权 SQL 生成（dry-run 字符串断言）；DSN 正确携带/省略 `sslrootcert`，Windows 路径、空格、反斜杠与引号经 lib/pq 解析 roundtrip |
| api | 登录失败 401/成功 cookie；未鉴权 401；change-password 错误旧密码 400；preset `sslrootcert` 创建/更新/回读与非法控制字符/超长拒绝；CA PEM 上传格式校验、受管落盘、替换/清空/删除生命周期、手动目录外文件不误删、响应/审计不回显 PEM；agent contract/token/provision 校验/feedback/限流（httptest）；token 响应拆分 `usage_status`/`validity_status` 且覆盖 used+expired/revoked 组合 |
| store(agent) | token hash 保存、过期/吊销不可消费、并发消费仅一次成功、feedback pending/valid/rejected 落库 |

## 2. 真实联调（手工脚本化，阿里云 RDS，全部经本工具 API）

前置：创建预设（凭据取自 Windows 凭据管理器，不经对话明文）→ 测试连接成功。
真实 PG smoke/integration 的 preset 必须使用 `db_prefix=pgacl_smoke_`；`pgtest` 项目名固定带 `pgtest` 标识。
联调前后各快照一次 `SELECT datname FROM pg_database` 与 `SELECT rolname FROM pg_roles`，
对比差异必须恰好等于本工具创建/删除的对象。

| # | 用例 | 通过标准 |
|---|---|---|
| I1 | 启动初始化 | pem/db 生成；控制台打印初始密码；web 可打开登录页 |
| I2 | 登录 | 错误密码 401；正确进入；logout 后 401 |
| I3 | 建项目 pgtest_demo1 | DB `pgacl_smoke_pgtest_demo1` 存在；`pgacl_smoke_pgtest_demo1_admin`/`_ro` 角色存在 |
| I4 | admin 能力 | 用 admin 连上 CREATE TABLE t1 并插入行成功 |
| I5 | readonly 能力 | ro 可读 t1；写 t1 报错；建表报错 |
| I6 | 正向隔离 | ro/admin 连 postgres 库被拒（无 CONNECT）；`psql` 以 ro 连本库成功 |
| I7 | public 收口 | 项目库内 `\dn+ public` 无 PUBLIC 授权；实例 postgres 库 public schema 授权联调前后不变 |
| I8 | 未来表默认权限 | admin 新建 t2，ro 立即可读（无需任何手工授权） |
| I9 | 自定义账号矩阵 | 建 custom 账号 u1：t1 授 SELECT+INSERT 不授 UPDATE/DELETE → 验证增读成功、改删失败；t2 不授权 → 不可见 |
| I10 | 序列连带 | t1 有 serial 主键，u1 INSERT 不手工授权序列即成功 |
| I11 | 默认权限行 | 给 u1 默认 SELECT → admin 新建 t3 → u1 立即可读 t3 |
| I12 | 刷新授权 | 手工改矩阵后保存 + refresh，权限收敛与矩阵一致 |
| I13 | 删项目 | 库与全部角色消失；快照对比无残留 |
| I14 | 边界负例 | API 尝试操作非本工具对象（构造请求）→ 拒绝 |
| I15 | 未保存授权提示 | 勾选/取消任一权限后立即显示「修改尚未保存，并不会生效」；恢复原勾选提示消失；保存成功后提示消失 |
| I16 | 未保存切换确认 | dirty 状态切换账号标签页弹窗；「留在当前标签」不切换且保留编辑态；「丢弃并切换」后返回原账号时恢复服务端已保存状态 |
| I17 | agent provisioning | WebUI 创建 token 明文仅显示一次；agent 按 contract 申请 `pgtest_agentdemo` 的 admin/custom 成功；库/角色与 WebUI 创建一致且带 `pgacl_smoke_` 前缀；token 变 used，重复使用 410 |
| I18 | agent custom 默认权限 | custom account 的 default_grants 对之后由 `<db>_admin` 创建的新表生效；既有表不被授权 |
| I19 | agent feedback | token 可提交 feedback；WebUI 可见；valid 标记成功；rejected 无理由被拒、有理由成功且处理人/时间/理由可见 |
| I20 | token revoke/expire | revoke 后 provisioning 403、feedback 403；过期后 410；删除有 active token 的 preset 返回 409 |
| I21 | preset CA 根证书路径 | WebUI/API 可保存并回显 `sslrootcert`；`sslmode=require` 且路径不存在时连接行为符合 lib/pq（不因冗余 rootcert 失败）；RDS 开启 SSL 后，`verify-full` + 正确 CA 路径测试连接成功（依赖云平台配置，单独标注） |
| I22 | preset CA PEM 上传 | WebUI 选择合法 PEM 后随预设一步保存；`sslrootcert` 自动指向受管 ca/ 文件且内容一致；非法 PEM/私钥/坏 X.509/超大文件被拒；替换上传与清空后旧受管文件消失；删除预设后文件消失；手动目录外 CA 文件不被误删；RDS `verify-full` 实测仍按 I21 单独标注 |
| I23 | Agent WebUI 契约入口与使用指南 | `#/agent` 显示与当前浏览器 origin 一致的完整契约地址并可复制；创建 token 后点击「生成 agent 使用指南」可见包含契约 URL、token、provisioning/feedback 调用方式、一次性语义与安全提醒的完整文字；关闭后无法再看明文/指南 |
| I24 | Agent token 状态拆分与导航 | token 表格分列使用状态/有效状态；used 不使用绿色有效徽标，used+valid 与 expired/revoked 可区分；顶栏「超管预设」可从 Agent 返回 `#/presets`；token 行内预设名可跳转对应 `#/presets/{id}` |

## 3. 构建验证

- `dist/pgacl-preset.exe` 为 PE32+（Windows 运行冒烟）
- `dist/pgacl-preset-linux-amd64` 为 ELF x86-64（`file` 或 `head -c 4` 魔数验证）

## 4. 安全检查

- `git grep` 秘密扫描：无密码/token/pem 内容入仓
- cookie 带 HttpOnly；bcrypt 散列；密文不落明文；日志无密码
- SQL 注入抽查：项目名/label 非法字符被拒
