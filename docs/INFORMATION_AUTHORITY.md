# INFORMATION_AUTHORITY — 信息权威来源

本文定义事实、政策、状态、决策的唯一权威位置。机器可读 registry 见 `docs/authority-registry.json`；两者必须同步。

## 1. 分类

| 类型 | 权威位置 | 说明 |
|---|---|---|
| 当前阶段/批准门/未决事项 | `docs/PROJECT_STATUS.md` | 只写仓库/人工控制状态 |
| 本地验证历史观察 | `docs/PROJECT_STATUS.md` 验证快照 | 必须带日期/命令/结果，不冒充当前 HEAD |
| CI/远端/open PR/branch protection 当前值 | GitHub/API/CI 系统 | 仓库内只写查询入口，不写实时状态 |
| 决策与批准证据 | `docs/DECISIONS.md` | D-xxxx heading 唯一定义 |
| 需求与验收 | `docs/PRD.md` / `docs/TEST_PLAN.md` | 实质变化先 CR |
| 架构与权限实现 | `docs/ARCHITECTURE.md` | 实现细节权威 |
| 开发命令 | `docs/DEVELOPMENT.md` | 命令变化即写 |
| Git 身份/远端/push 政策 | `docs/GIT_GOVERNANCE.md` | 操作细节权威 |
| 分支/PR/main 门禁 | `docs/BRANCHING.md` | 远端分支生命周期权威 |
| worktree/任务卡 | `docs/WORKTREE_GOVERNANCE.md` | 本机并行机制权威 |
| 产物生命周期 | `docs/ARTIFACT_GOVERNANCE.md` | smoke/dist/tooling 产物权威 |
| CI/CD 政策 | `docs/CI_CD.md` | workflow 细节看实际配置 |
| 版本政策 | `docs/VERSIONING.md` | VERSION/tag/CHANGELOG 关系 |
| 安全威胁模型 | `docs/THREAT_MODEL.md` | 资产/边界/泄漏响应 |
| License | `LICENSE` + `docs/DECISIONS.md` | LICENSE 是文本权威，决策记录选择理由 |

## 2. 规则

1. 新事实先归一类；不能归类时在本文和 registry 新增权威位置。
2. 其他文档引用权威位置，不复制易变内容。
3. 外部实时状态不得写成仓库当前值；只允许带时间戳的历史观察。
4. 机器能检查的一致性由 `scripts/check_doc_authority.py`、`scripts/check_project_status.py`、`scripts/check_doc_lifecycle.py` 强制。
