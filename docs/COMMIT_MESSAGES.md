# COMMIT_MESSAGES — pgacl-preset

## 格式

```
<type>: <中文摘要，70 字内，句号省略>

为什么：<动机/问题，一两句>

变更：<改了什么，可按文件/模块分点>

边界：<没改什么、影响面、兼容性>

验证：<实际运行过的命令与结果；未运行写"未验证"及原因>
```

- type 英文机器可读：`feat|fix|docs|chore|refactor|test|build`。
- 摘要正文中文；正文四段式是本项目记忆的核心，不得省略「验证」。
- 单条 commit 聚焦一件事；初始化骨架可一条，但正文仍需完整。

## 禁止

- 任何 AI 署名（Co-Authored-By、Generated with、🤖 等）。
- 英文-only 摘要（无既有英文惯例，本项目自始中文）。
- 秘密值、主机密码、token、PEM 内容出现在任何字段。

## 参考实例（用户既有项目风格）

```
fix: byte-safe policy extraction; add UTF-8 BOM for PS 5.1 CJK parsing
docs: record AI signature convention (allow, per user decision)
```

（本项目正文信息密度要求高于上例，四段式必须齐全。）
