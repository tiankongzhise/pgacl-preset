#!/usr/bin/env python3
"""检查 PROJECT_STATUS 当前快照不写入外部可变事实的“当前值”。

背景：CI 结果、远端 SHA、分支保护配置、open PR 数量、runtime 安装状态的权威在仓库之外。
一个提交不可能记录该提交自身的 CI 结果；把这类“当前值”写进状态文件，写入的一刻就已经过期。
因此当前快照只允许仓库/人工控制状态，外部事实放“外部可变事实索引”，带时间的观察放验证快照。

本脚本是参考实现；复制进目标项目后可按实际调整 section 名称和规则。
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

# 当前快照 section 中的禁用模式：(编译后的正则, 说明)
FORBIDDEN_PATTERNS: list[tuple[re.Pattern[str], str]] = [
    (
        re.compile(r"\b[0-9a-f]{40}\b"),
        "完整 git SHA：当前 HEAD/远端 SHA 是外部可变事实，应现场 `git rev-parse`/`git ls-remote` 查询",
    ),
    (
        re.compile(r"CI.{0,24}(通过|成功|失败|passed|success|failed|passing|failing)", re.IGNORECASE),
        "CI 结果断言：CI 当前 pass/fail 的权威是 CI 系统/commit Checks，不得写入当前快照",
    ),
    (
        re.compile(r"(通过|成功|失败|passed|success|failed|passing|failing).{0,24}\bCI\b", re.IGNORECASE),
        "CI 结果断言：CI 当前 pass/fail 的权威是 CI 系统/commit Checks，不得写入当前快照",
    ),
    (
        re.compile(r"(远端|远程|remote|origin)\S{0,12}(当前|目前)(为|是|：|:)", re.IGNORECASE),
        "远端当前值断言：远端 SHA/状态必须现场查询，不得写成静态当前值",
    ),
    (
        re.compile(r"(分支保护|branch\s*protection).{0,24}(已启用|已配置|已开启|enabled|enforced|active)", re.IGNORECASE),
        "分支保护当前配置断言：平台配置是外部事实，仓库内只记录政策要求和带时间的历史核验",
    ),
]

REQUIRED_SECTIONS = ["当前快照", "外部可变事实索引", "验证快照"]


def extract_section(text: str, section_name: str) -> tuple[int, str] | None:
    """提取 `## <section_name>` 标题到下一个二级标题之间的内容。返回 (起始行号, 内容)。"""
    lines = text.splitlines()
    start = None
    for index, line in enumerate(lines):
        heading = line.strip()
        if heading.startswith("## ") and section_name in heading:
            start = index
            break
    if start is None:
        return None
    end = len(lines)
    for index in range(start + 1, len(lines)):
        if lines[index].strip().startswith("## "):
            end = index
            break
    return start + 1, "\n".join(lines[start:end])


def scan_snapshot(text: str, section_name: str = "当前快照") -> list[str]:
    errors: list[str] = []
    extracted = extract_section(text, section_name)
    if extracted is None:
        errors.append(f"找不到 `## {section_name}` section；无法验证当前快照是否写入外部实时状态")
        return errors
    start_line, content = extracted
    for offset, line in enumerate(content.splitlines()):
        lineno = start_line + offset
        for pattern, reason in FORBIDDEN_PATTERNS:
            if pattern.search(line):
                errors.append(f"第 {lineno} 行命中禁用表述：{reason}。行内容：{line.strip()[:80]}")
    return errors


def check_required_sections(text: str) -> list[str]:
    errors: list[str] = []
    for section in REQUIRED_SECTIONS:
        if extract_section(text, section) is None:
            errors.append(f"缺少 `## {section}` section；三层时间语义要求区分当前快照/外部事实索引/历史观察")
    return errors


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--file", default="docs/PROJECT_STATUS.md", help="状态文件路径")
    parser.add_argument("--section", default="当前快照", help="当前快照 section 名（按二级标题子串匹配）")
    parser.add_argument(
        "--require-sections",
        action="store_true",
        help="额外要求文件具备三层结构：当前快照/外部可变事实索引/验证快照",
    )
    args = parser.parse_args()

    path = Path(args.file)
    if not path.exists():
        print(f"状态文件不存在：{path}", file=sys.stderr)
        return 2
    text = path.read_text(encoding="utf-8")

    errors = scan_snapshot(text, args.section)
    if args.require_sections:
        errors.extend(check_required_sections(text))

    if errors:
        print("PROJECT_STATUS 时间语义检查失败：")
        for error in errors:
            print(f"- {error}")
        print("\n修复方向：把外部可变事实移入“外部可变事实索引”（只写权威来源与核对时机），")
        print("把带时间的观察移入验证快照；当前快照只保留仓库/人工控制状态。")
        return 1
    print("PROJECT_STATUS 时间语义检查通过")
    return 0


if __name__ == "__main__":
    sys.exit(main())
