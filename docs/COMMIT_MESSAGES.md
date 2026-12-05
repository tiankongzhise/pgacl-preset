# COMMIT_MESSAGES — pgacl-preset

## 机器格式

```
<type>(<可选 scope>): <中文摘要>

为什么：<动机/问题，一两句>

变更：<改了什么，可按文件/模块分点>

边界：<没改什么、影响面、兼容性>

验证：<实际运行过的命令与结果；未运行写"未验证"及原因>
```

机器检查的精确口径：

- type 英文小写：`feat|fix|docs|style|refactor|test|chore|ci|perf|revert`。
- 首行必须是 `<type>: ` 或 `<type>(scope): `；scope 使用小写字母数字及 `._/-`。
- 摘要必须含中文，且不能是「更新」「修改」「修复问题」等低信息量词。
- 完整首行不超过 72 显示列；中文宽字符按 2 列估算。
- 正文必须含中文；去掉空白与 `验证：` 行后至少 30 个可见字符。
- `验证：` 行必填且内容非空；未运行必须写明未运行及原因。
- merge commit 默认结构性豁免；`scripts/check_commit_messages.py --include-merges` 只用于严格诊断。
- 检查命令：单条 stdin/file 或 `python scripts/check_commit_messages.py --git-range <range>`。

## 内容原则

- 摘要正文中文；正文四段式是本项目记忆的核心，不得省略「验证」。
- 单条 commit 聚焦一件事；初始化骨架可一条，但正文仍需完整。
- type 机器可读，scope 可选；不要为了凑格式写无意义 scope。

## 禁止

- 任何 AI 署名（Co-Authored-By、Generated with、🤖 等）。
- 英文-only 摘要（无既有英文惯例，本项目自始中文）。
- 秘密值、主机密码、token、PEM 内容出现在任何字段。

## 参考实例

```
fix: 修复授权矩阵未保存切换无提醒

为什么：用户在矩阵编辑后切换账号会静默丢弃未保存修改，误以为授权已生效。

变更：增加 dirty 状态跟踪、未保存提示和切换确认；保存或还原后清除提示。

边界：不改授权矩阵语义和后端 API；只改 WebUI 编辑态保护。

验证：node --check web/app.js 通过；mock API 浏览器实测通过。
```
