# DEPLOYMENT — Linux 生产部署

> 读者：运维/部署者。前置：已从 Release 下载 `pgacl-preset-linux-amd64.tar.gz` 或自行 `bash scripts/build.sh` 构建。

## 1. 部署要求

| 项 | 要求 |
|---|---|
| 系统 | Linux x86_64（静态链接，无 libc 依赖，任意发行版） |
| 网络 | 能连通目标 PostgreSQL 实例的 5432（或自定义端口） |
| PG | 目标实例存在一个可 `CREATE ROLE`/`CREATE DATABASE` 的高权账号（如 RDS 主账号） |
| 权限 | 运行用户无需 root，普通用户即可 |

## 2. 安装（5 分钟）

```bash
mkdir -p /opt/pgacl-preset && cd /opt/pgacl-preset
tar xzf pgacl-preset-linux-amd64.tar.gz   # 得到 pgacl-preset 与 web/
chmod +x pgacl-preset
./pgacl-preset                            # 首次启动验证
```

首次启动自动完成三件事（留意终端输出）：

1. 生成加密密钥 `pgacl.pem`（0600）——**丢失则已存预设密码永远无法解密**
2. 生成 SQLite `pgacl.db`
3. **stderr 打印一次初始管理员密码**——立即登录并修改；遗忘可设 `PGACL_ADMIN_PASSWORD` 重启重置

## 3. systemd 常驻（推荐）

`/etc/systemd/system/pgacl-preset.service`：

```ini
[Unit]
Description=pgacl-preset
After=network.target

[Service]
Type=simple
User=pgacl
WorkingDirectory=/opt/pgacl-preset
Environment=PGACL_ADDR=127.0.0.1:8080
ExecStart=/opt/pgacl-preset/pgacl-preset
Restart=on-failure
# 初始密码排障/重置时临时加：Environment=PGACL_ADMIN_PASSWORD=xxx

[Install]
WantedBy=multi-user.target
```

```bash
useradd -r -s /usr/sbin/nologin pgacl
chown -R pgacl:pgacl /opt/pgacl-preset
systemctl enable --now pgacl-preset
journalctl -u pgacl-preset -f    # 查日志
```

## 4. 反向代理 TLS（生产必做）

工具本身明文 HTTP，**不要**直接暴露公网。Nginx 示例：

```nginx
server {
    listen 443 ssl;
    server_name pgacl.example.com;
    ssl_certificate     /etc/nginx/certs/pgacl.pem;
    ssl_certificate_key /etc/nginx/certs/pgacl.key;
    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
    }
}
```

`PGACL_ADDR` 保持 `127.0.0.1:8080` 只监听回环。无域名内网使用至少应限制访问来源（防火墙/安全组）。

## 5. PostgreSQL SSL CA（可选）

如果使用 `verify-ca`/`verify-full` 连接云 PostgreSQL，推荐直接在 WebUI 预设表单选择「上传 CA PEM」并保存。服务端会校验 PEM/X.509 格式，把文件随机命名保存到受管目录（默认 `/opt/pgacl-preset/ca`，可用 `PGACL_CA_DIR` 覆盖），并自动配置该预设的 `sslrootcert`。

受管 `ca/` 目录由服务运行用户独占读写；不要手工放置、编辑或删除其中文件。替换上传、清空路径或删除预设时，服务端会清理对应受管文件。高级场景仍可手工把 CA 放在受管目录之外（例如 `/opt/pgacl-preset/aliyun-rds-ca.pem`）并在「CA 根证书路径（高级）」填写绝对路径。

CA 是公钥证书不是密码，但其完整性影响服务器身份验证。该文件不属于 `pgacl.db`/`pgacl.pem` 的秘密备份；恢复或迁移后可重新上传。若希望减少恢复步骤，可额外备份 `ca/` 目录，但它不是解密秘密。

## 6. 备份与恢复

**秘密备份 = 两个文件，缺一不可**：`pgacl.db`（全部业务数据）+ `pgacl.pem`（解密钥匙）。受管 CA 目录 `ca/` 不是秘密备份的必需部分，可按需一并备份；丢失后重新上传云厂商 CA 即可。

```bash
# 备份（运行中可直接拷贝，SQLite 单写入者短时间一致；严谨做法先 systemctl stop）
cp pgacl.db pgacl.pem /backup/pgacl-$(date +%F)/
```

恢复：文件放回原目录重启即可。**只恢复 db 没有 pem = 预设密码全部不可用**（需逐个重新录入）。

## 7. 升级

```bash
systemctl stop pgacl-preset
cp pgacl-preset pgacl-preset.bak         # 备份旧二进制
tar xzf pgacl-preset-linux-amd64.tar.gz  # 覆盖二进制与 web/
systemctl start pgacl-preset
```

db/pem 不受影响；schema 自动迁移（`store` 启动时执行幂等 DDL）。静态资产已带 `Cache-Control: no-cache`，用户浏览器**无需**强刷即自动拿到新前端。

## 8. 环境变量全表

| 变量 | 默认 | 说明 |
|---|---|---|
| `PGACL_ADDR` | `:8080` | 监听地址，反代场景用 `127.0.0.1:8080` |
| `PGACL_KEY_PATH` | `<exe目录>/pgacl.pem` | 密钥位置；缺失自动生成并尝试写入用户级环境变量 |
| `PGACL_DB_PATH` | `<exe目录>/pgacl.db` | SQLite 路径 |
| `PGACL_WEB_DIR` | `<exe目录>/web` | 前端目录 |
| `PGACL_CA_DIR` | `<exe目录>/ca` | WebUI 上传 CA PEM 的受管目录；服务自动创建，禁止手工管理其中文件 |
| `PGACL_ADMIN_USER` | `admin` | 管理员用户名 |
| `PGACL_ADMIN_PASSWORD` | — | 设置则**每次启动重置**管理员密码（排障用，平时勿设） |
| `PGACL_LOG_PATH` | `<exe目录>/pgacl.log` | 运行日志文件路径 |

## 9. 日志与审计

- **运行日志**：双写 stderr 与 `pgacl.log`（0600 追加）。含每个 API 请求的方法/路径/状态/耗时/IP，
  以及每次云端 PG 操作（建库/授权/核查等）的耗时——「本地慢还是云端慢」看这两类行即可定位。
  文件无内置轮转，长期运行建议 logrotate 或定期归档。
- **行为审计**：sqlite `audit_log` 表，UI「审计日志」页可查询筛选。
  审计写库失败时自动降级追加到 `pgacl-audit-fallback.jsonl`（与 db 同目录），
  UI 审计页出现黄色警告卡，点「导回审计库」事务性导回并清空文件。
  备份建议把 `pgacl.log` 一并纳入（非必需，但安全审计需要）。

## 10. 排障速查

| 症状 | 排查 |
|---|---|
| 启动即退出 | 看 stderr——多为 pem 不可读/db 目录无写权限/端口占用 |
| 登录总 401 | 密码错；或 `PGACL_ADMIN_PASSWORD` 重启重置 |
| 建项目报权限不足 | 预设账号在 PG 实例上无 `CREATE ROLE/DATABASE`（RDS 需主账号） |
| 忘记初始密码 | `Environment=PGACL_ADMIN_PASSWORD=新密码` 重启→登录→改密→去掉该变量再重启 |
| 升级后页面异常 | 静态资产已 no-cache 理论上不会；硬刷新一次仍异常则查 web/ 是否一并更新 |
