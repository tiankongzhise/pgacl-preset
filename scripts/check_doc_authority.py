#!/usr/bin/env python3
"""根据 authority registry 检查权威文档存在性与 forbidden stale phrases。"""
from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

DEFAULT_EXCLUDES = {".git", "node_modules", ".venv", "venv", "dist", "build", "__pycache__"}


def relpath(path: Path, root: Path) -> str:
    return path.relative_to(root).as_posix()


def is_excluded(path: Path, patterns: list[str]) -> bool:
    posix = path.as_posix()
    return any(path.match(pattern) or posix.startswith(pattern.rstrip("/**") + "/") for pattern in patterns)


def iter_markdown(root: Path, registry: dict) -> list[Path]:
    scan = registry.get("scan", {})
    excludes = scan.get("exclude", [])
    includes = scan.get("include") or ["**/*.md"]
    candidates = set()
    for pattern in includes:
        candidates.update(path for path in root.glob(pattern) if path.is_file())
    result = []
    for path in candidates:
        if path.suffix.lower() != ".md":
            continue
        rel = path.relative_to(root)
        if any(part in DEFAULT_EXCLUDES for part in rel.parts):
            continue
        if is_excluded(rel, excludes):
            continue
        result.append(path)
    return sorted(result)


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--registry", default="docs/authority-registry.json")
    parser.add_argument("--root", default=".")
    args = parser.parse_args()
    root = Path(args.root).resolve()
    registry_path = root / args.registry
    if not registry_path.exists():
        print(f"error: registry 不存在：{registry_path}", file=sys.stderr)
        return 2
    registry = json.loads(registry_path.read_text(encoding="utf-8"))
    errors: list[str] = []
    facts = registry.get("facts", [])
    if not facts:
        errors.append("registry 中没有任何 facts")

    for fact in facts:
        authority = fact.get("authority")
        if not authority:
            errors.append(f"fact {fact.get('id', '<missing id>')} 缺少 authority")
            continue
        if not (root / authority).exists():
            errors.append(f"权威文档不存在：{authority}（{fact.get('id')}）")

    markdown_files = iter_markdown(root, registry)
    for fact in facts:
        fact_id = fact.get("id", "<missing id>")
        allowed = set(fact.get("allowedIn", [])) | {fact.get("authority", "")}
        phrases = fact.get("forbiddenElsewhere", [])
        if not phrases:
            continue
        for path in markdown_files:
            rel = relpath(path, root)
            if rel in allowed:
                continue
            text = path.read_text(encoding="utf-8", errors="replace")
            for lineno, line in enumerate(text.splitlines(), 1):
                for phrase in phrases:
                    if phrase and phrase in line:
                        errors.append(f"{rel}:{lineno}: forbidden stale phrase `{phrase}`，权威来源为 {fact.get('authority')}（{fact_id}）")

    if errors:
        print("文档权威来源检查失败：")
        print("\n".join(errors))
        return 1
    print("文档权威来源检查通过")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
