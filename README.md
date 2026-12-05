# pgacl-preset

PostgreSQL 项目数据库权限自助管理工具。

预设若干组 PostgreSQL 超管连接（AES 加密存本地 SQLite），登录后选择预设，按
**「一个项目 = 一个数据库」**创建带前缀的数据库，自动生成管理员/只读账号，
并支持自定义账号的表级 SELECT/INSERT/UPDATE/DELETE 细分授权。

全部**正向授权**：每个项目库单独收口 public，不依赖、不修改 PostgreSQL 实例级默认授权。
本工具只管理自己创建（带前缀）的数据库与角色，绝不触碰实例上的其他对象——
因此依赖 public 授权体系的项目（如 supabase 部署）不应通过本工具建库，也不受影响。

## 快速开始

```bash
# 构建（Windows/Linux 双平台产物在 dist/）
bash scripts/build.sh

# 运行：把 web/ 目录与二进制放同一目录，启动即可
./pgacl-preset        # 默认监听 :8080
```

首次启动自动生成 `pgacl.pem`（加密密钥，0600）与 `pgacl.db`，并在控制台打印一次初始管理员密码。

### 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `PGACL_ADDR` | `:8080` | 监听地址 |
| `PGACL_KEY_PATH` | `<exe目录>/pgacl.pem` | 加密密钥 PEM 位置，缺失自动生成并设置 |
| `PGACL_DB_PATH` | `<exe目录>/pgacl.db` | SQLite 路径 |
| `PGACL_ADMIN_USER` | `admin` | 管理员用户名（首次建号） |
| `PGACL_ADMIN_PASSWORD` | — | 设置则启动时重置管理员密码 |

生产部署（Linux）：二进制 + `web/` 同目录即可，建议 systemd + 反向代理 TLS。
备份 = `pgacl.db` + `pgacl.pem` 两件，缺一不可解密。

## 文档

- **使用：`docs/USER_GUIDE.md`（用户手册）**；**部署：`docs/DEPLOYMENT.md`（Linux 生产部署）**
- 需求：`docs/PRD.md`；架构与授权实现细节：`docs/ARCHITECTURE.md`
- 开发/构建/联调红线：`docs/DEVELOPMENT.md`；验收：`docs/TEST_PLAN.md`
- 协作规则入口：`AGENTS.md`

## License

LGPL-2.1-only。许可证全文见 `LICENSE`；版本与发布规则见 `docs/VERSIONING.md`。
