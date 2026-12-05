# CI/CD — 触发、门禁与发布边界

本文是 CI/CD 政策权威。实际 workflow 配置见 `.github/workflows/`，实际运行结果以 GitHub Actions 为权威；仓库内不写“当前 CI 状态”。

## 1. 工作流

| workflow | 触发 | 用途 |
|---|---|---|
| `ci` | push 到 `main`；所有 pull request | 静态检查、单元测试、Linux smoke、Windows 交叉编译 |
| `release` | push `v*` tag | 构建双平台产物、打包、创建 GitHub Release |

## 2. CI 必需检查

PR 合并必须通过 check context：`verify`。

`verify` 至少覆盖：

- `bash scripts/check_docs.sh`（秘密/产物/文档/格式/vet/治理检查）
- `go test ./cmd/... ./internal/...`
- Linux 原生 smoke
- Windows 产品二进制交叉编译

CI 不覆盖项必须靠本地或人工验收补：真实 PostgreSQL 联调、浏览器交互细节、Windows 原生运行、真实 release 附件验收。

GitHub Actions 使用临时 HTTPS checkout 且不配置仓库本地身份；因此 `check_git_policy.py` 的本机 remote/identity 检查只在开发者机器和 prepush 中执行，不作为 ephemeral CI checkout 检查。CI 仍执行秘密扫描、产物入库检查、commit message、AGENTS mutation、文档/版本治理与 Go/前端检查。

## 3. PR/push 分工

- push 到功能分支本身不是合并许可。
- PR 是 main 的唯一入口；`verify` 是硬门禁。
- main 受保护，禁止 direct push/force push/delete。
- main 上 push 触发的 CI 是合并后核对，不可替代 PR 预合并门禁。

## 4. 本地镜像

push 前本地应跑：

```bash
python scripts/check_prepush.py
```

该命令镜像 CI 的文档/秘密/commit/version/git policy 检查；行为测试仍按 `docs/DEVELOPMENT.md` 执行。

## 5. Release 边界

- release 只由用户明确授权的 annotated `v*` tag 触发。
- tag 版本必须与 `VERSION` 一致；release VERSION 不得带 `-dev`。
- `--generate-notes` 只是草稿，不替代 CHANGELOG 与人工核验。
- 不自动启用 CD、签名、SBOM、依赖扫描或部署；如需引入必须另开 CR。
