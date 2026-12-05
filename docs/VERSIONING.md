# VERSIONING — 版本与发布控制

本文定义版本号、`VERSION`、tag、CHANGELOG 与 release 授权边界。

## 1. 事实来源

| 事实 | 权威位置 |
|---|---|
| 版本政策 | 本文 |
| 当前开发目标版本 | 根目录 `VERSION` |
| 用户可见变更 | `CHANGELOG.md` |
| release 事件 | annotated git tag `vX.Y.Z` 与 GitHub Release |
| release 执行配置 | `.github/workflows/release.yml` |
| 实际 release 运行结果 | GitHub Actions/Releases（仓库外现场查询） |

## 2. 版本规则

- 使用 Semantic Versioning 2.0.0：`MAJOR.MINOR.PATCH`。
- pre-1.0 阶段不承诺跨 minor 的兼容性；破坏性行为必须写 CR 和 CHANGELOG。
- 日常开发目标版本使用 `-dev` prerelease，例如 `0.2.1-dev`。
- release tag 使用 `v` 前缀；tag 去前缀后必须与 `VERSION` 完全一致。
- `-dev` 不得作为正式发布 tag。

## 3. 流程

1. 普通 feature/fix/chore PR 不随意修改 `VERSION`。
2. release preparation 从最新 main 开 `release/vX.Y.Z` 分支。
3. release prep 修改 `VERSION` 为目标 release 版本并更新 `CHANGELOG.md`。
4. PR CI 通过后 squash merge。
5. main CI 通过后，由用户明确授权创建 annotated tag `vX.Y.Z`。
6. tag push 触发 release workflow；附件存在性和大小需核验。
7. 发布后下一开发周期再把 `VERSION` 调整为下一 `-dev` 目标。

## 4. 检查

```bash
python scripts/check_version.py
# tag/release 上下文
python scripts/check_version.py --require-release
```
