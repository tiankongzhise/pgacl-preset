# Changelog

本项目使用 Semantic Versioning；版本规则见 `docs/VERSIONING.md`。

## Unreleased

## v0.5.0 - 2026-12-25

### Added

- Agent 页面展示可复制的公开契约地址；创建一次性 token 后可生成包含契约 URL、token、provision/feedback 示例与安全提醒的完整 agent 使用指南（CR-0008）。

### Changed

- Agent token 状态拆分为使用状态与有效状态；管理 API 保留兼容 `status` 并新增 `usage_status` / `validity_status`，避免单一绿色 `used` 状态混淆 provisioning 消费与 token 自身有效性（CR-0008）。

### Fixed

- 顶部导航新增「超管预设」入口，Agent token 列表中的预设名可直接跳转对应预设详情，改善多预设下的来回导航（CR-0008）。

## v0.4.0 - 2026-12-07

### Added

- 预设表单支持直接上传 CA PEM：服务端校验 X.509、随机命名保存到受管 `ca/` 目录并自动配置 `sslrootcert`；替换、清空或删除预设时按生命周期清理受管文件，仍保留手动路径高级选项（CR-0007）。

## v0.3.0 - 2026-12-06

### Added

- 预设级 PostgreSQL CA 根证书路径（`sslrootcert`）：WebUI/API 可配置并在 `verify-ca`/`verify-full` 管理连接中使用（CR-0006）。

### Fixed

- PostgreSQL keyword/value 连接串按连接串语法转义，避免密码或 Windows CA 路径中的反斜杠/引号被 SQL literal 形式错误编码。

## v0.2.1 - 2026-12-06

### Governance

- 建立测试/工具/构建产物生命周期治理；smoke/integration 对象强制带测试标识（CR-0004）。
- 建立 main 分支保护、PR+CI 门禁、版本治理、文档权威与安全威胁模型治理（CR-0005）。
- 仓库许可证明确为 LGPL-2.1-only；release workflow 增加 VERSION/tag 一致性检查。

## v0.2.0 - 2026-12-05

### Added

- agent 一次性 access token、公开契约、provisioning 与 feedback 治理。
- WebUI agent token 创建、吊销与反馈处理。

### Validation

- 真实阿里云 RDS PostgreSQL 联调 61/61 通过，最终数据库与角色清单回到基线。

## v0.1.1 - 2026-12-04

### Fixed

- 授权矩阵未保存变更提醒、切换确认与界面澄清。

## v0.1.0 - 2026-12-04

### Added

- PostgreSQL 项目数据库权限自助管理首个完整实现。
- CI/release 流水线与 Linux 部署、用户文档。
