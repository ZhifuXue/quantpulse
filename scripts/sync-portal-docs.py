#!/usr/bin/env python3
"""Synchronize & verify QuantPulse usage and multi-broker account guides in docs/index.html and README.md.

Reads authoritative definitions directly from the Go backend:
  - backend/internal/broker/registry.go      (registered broker IDs)
  - backend/internal/broker/bridge_adapter.go (local bridge ports)
  - backend/main.go                          (embedded bridge filenames)
  - backend/internal/strategy/strategies.go  (builtin strategies count)
  - backend/internal/strategy/symbol_fusion.go (native specialist genes count)
  - backend/internal/ai/brain.go             (AI provider presets)

Usage:
  python3 scripts/sync-portal-docs.py          # Refresh stamp blocks & verify
  python3 scripts/sync-portal-docs.py --verify # Verify only (exit 1 on drift or missing docs)
"""
from __future__ import annotations

import argparse
import os
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
PORTAL_PATH = ROOT / "docs" / "index.html"
README_PATH = ROOT / "README.md"

HTML_START = "<!-- QP-DOC-STAMP-START -->"
HTML_END = "<!-- QP-DOC-STAMP-END -->"
MD_START = "<!-- QP-README-STAMP-START -->"
MD_END = "<!-- QP-README-STAMP-END -->"

REQUIRED_ANCHORS = ("quickstart", "accounts", "ai-brain", "faq", "downloads", "ota-update")


def parse_facts() -> dict:
    registry_src = (ROOT / "backend/internal/broker/registry.go").read_text(encoding="utf-8")
    m_order = re.search(r"order\s*:=\s*\[\]string\{([^}]+)\}", registry_src)
    if not m_order:
        raise RuntimeError("Could not parse broker order from registry.go")
    brokers = re.findall(r'"([a-z0-9_]+)"', m_order.group(1))

    bridge_src = (ROOT / "backend/internal/broker/bridge_adapter.go").read_text(encoding="utf-8")
    ports = sorted(set(re.findall(r"http://127\.0\.0\.1:(\d+)", bridge_src)))

    main_src = (ROOT / "backend/main.go").read_text(encoding="utf-8")
    m_bridges = re.search(r"func loadEmbeddedBridges\(\).*?^\}", main_src, re.S | re.M)
    if not m_bridges:
        raise RuntimeError("Could not locate loadEmbeddedBridges() in backend/main.go")
    bridge_files = re.findall(r'Filename:\s*"([^"]+)"', m_bridges.group(0))

    strat_src = (ROOT / "backend/internal/strategy/strategies.go").read_text(encoding="utf-8")
    strategies = re.findall(r'^\s*ID:\s*"([a-z0-9_]+)"', strat_src, re.M)

    fusion_src = (ROOT / "backend/internal/strategy/symbol_fusion.go").read_text(encoding="utf-8")
    m_genes = re.search(r"var geneDisplayLabels\s*=\s*map\[string\]string\{([^}]+)\}", fusion_src)
    if not m_genes:
        raise RuntimeError("Could not parse geneDisplayLabels from symbol_fusion.go")
    specialists = re.findall(r'^\s*"([a-z0-9_]+)":', m_genes.group(1), re.M)

    ai_src = (ROOT / "backend/internal/ai/brain.go").read_text(encoding="utf-8")
    m_presets = re.search(r"func ProviderPresets\(\).*?^\}", ai_src, re.S | re.M)
    if not m_presets:
        raise RuntimeError("Could not locate ProviderPresets() in backend/internal/ai/brain.go")
    ai_providers = re.findall(r'\bID:\s*"([a-z0-9_]+)"', m_presets.group(0))

    return {
        "brokers": brokers,
        "ports": ports,
        "bridge_files": bridge_files,
        "strategies_count": len(strategies),
        "specialists_count": len(specialists),
        "ai_providers": ai_providers,
    }


def render_html_stamp(version: str, facts: dict) -> str:
    return (
        f"{HTML_START}\n"
        f'      <div class="sync-strip">\n'
        f'        <span class="tag tag-green">文档随发版自动同步</span>\n'
        f'        <span id="guide-sync-meta" class="mono">'
        f'v{version} · 支持 {len(facts["brokers"])} 大交易接口 · {len(facts["bridge_files"])} 套官方桥接 · '
        f'{facts["strategies_count"]} 大原生策略 / {facts["specialists_count"]} 专核 · {len(facts["ai_providers"])} 大 AI 模型'
        f"</span>\n"
        f'        <span style="font-size:12px;">每次构建自动校验 <span class="mono">docs/index.html</span> 与 <span class="mono">README.md</span> 接入说明</span>\n'
        f"      </div>\n"
        f"      {HTML_END}"
    )


def render_readme_stamp(version: str, facts: dict) -> str:
    return (
        f"{MD_START}\n"
        f"> **文档随发版自动同步**：`v{version}` · 支持 **{len(facts['brokers'])} 大交易接口** · "
        f"**{len(facts['bridge_files'])} 套官方桥接** · "
        f"**{facts['strategies_count']} 大原生策略 / {facts['specialists_count']} 专核** · "
        f"**{len(facts['ai_providers'])} 大可选 AI 模型**（由 `scripts/sync-portal-docs.py` 自动校验与更新）\n"
        f"{MD_END}"
    )


def replace_block(text: str, start_marker: str, end_marker: str, replacement: str, label: str) -> str:
    pattern = re.compile(re.escape(start_marker) + r".*?" + re.escape(end_marker), re.S)
    if not pattern.search(text):
        raise RuntimeError(f"Missing stamp markers ({start_marker} ... {end_marker}) in {label}")
    return pattern.sub(lambda _m: replacement, text, count=1)


def verify(facts: dict, version: str | None = None) -> list[str]:
    errors: list[str] = []
    html = PORTAL_PATH.read_text(encoding="utf-8")
    md = README_PATH.read_text(encoding="utf-8")

    # 1. Required stamp markers & live counts
    for label, content, sm, em in (
        ("docs/index.html", html, HTML_START, HTML_END),
        ("README.md", md, MD_START, MD_END),
    ):
        m = re.search(re.escape(sm) + r"(.*?)" + re.escape(em), content, re.S)
        if not m:
            errors.append(f"{label}: missing stamp markers {sm} .. {em}")
            continue
        block = m.group(1)
        expected_tokens = [
            f'{len(facts["brokers"])} 大交易接口',
            f'{len(facts["bridge_files"])} 套官方桥接',
            f'{facts["strategies_count"]} 大原生策略 / {facts["specialists_count"]} 专核',
            f'{len(facts["ai_providers"])} 大' if label == "docs/index.html" else f'{len(facts["ai_providers"])} 大可选 AI 模型',
        ]
        if version:
            expected_tokens.append(f"v{version}")
        for tok in expected_tokens:
            if tok not in block:
                errors.append(f"{label}: stale stamp block (missing '{tok}')")

    # 2. Required anchors
    for anchor in REQUIRED_ANCHORS:
        if f'id="{anchor}"' not in html:
            errors.append(f'docs/index.html: missing required section anchor id="{anchor}"')
    for anchor in ("#quickstart", "#accounts", "#ai-brain", "#ota-update"):
        if anchor not in md:
            errors.append(f"README.md: missing required portal anchor reference '{anchor}'")

    # 3. Every registered broker ID, local port, embedded bridge filename, and AI provider ID
    for label, content in (("docs/index.html", html), ("README.md", md)):
        for bid in facts["brokers"]:
            if not re.search(rf"\b{re.escape(bid)}\b", content):
                errors.append(f"{label}: missing broker ID '{bid}'")
        for port in facts["ports"]:
            if port not in content:
                errors.append(f"{label}: missing local bridge port '{port}'")
        for bf in facts["bridge_files"]:
            if bf not in content:
                errors.append(f"{label}: missing embedded bridge filename '{bf}'")
        for pid in facts["ai_providers"]:
            if not re.search(rf"\b{re.escape(pid)}\b", content):
                errors.append(f"{label}: missing AI provider ID '{pid}'")

    return errors


def main() -> int:
    parser = argparse.ArgumentParser(description="Sync & verify QuantPulse portal and README docs.")
    parser.add_argument("--verify", action="store_true", help="Verify only without writing files.")
    args = parser.parse_args()

    version = os.environ.get("QP_VERSION", "").strip()
    if not version:
        ver_file = ROOT / "VERSION"
        if ver_file.exists():
            version = ver_file.read_text(encoding="utf-8").strip()
    if not version:
        manifest_path = ROOT / "release-manifest.json"
        if manifest_path.exists():
            import json
            try:
                version = str(json.loads(manifest_path.read_text(encoding="utf-8")).get("version") or "1.1.0")
            except Exception:
                version = "1.1.0"
        else:
            version = "1.1.0"

    facts = parse_facts()

    if not args.verify:
        html = PORTAL_PATH.read_text(encoding="utf-8")
        new_html = replace_block(html, HTML_START, HTML_END, render_html_stamp(version, facts), "docs/index.html")
        new_html = re.sub(
            r'(<span[^>]*id="ver-badge"[^>]*>)v[0-9.]+([^<]*</span>)',
            rf'\g<1>v{version}\2',
            new_html,
            count=1,
        )
        if new_html != html:
            PORTAL_PATH.write_text(new_html, encoding="utf-8")

        md = README_PATH.read_text(encoding="utf-8")
        new_md = replace_block(md, MD_START, MD_END, render_readme_stamp(version, facts), "README.md")
        if new_md != md:
            README_PATH.write_text(new_md, encoding="utf-8")

    errors = verify(facts, version if not args.verify else os.environ.get("QP_VERSION", "").strip() or None)
    if errors:
        print("ERROR: QuantPulse portal/README documentation verification failed:", file=sys.stderr)
        for err in errors:
            print(f"  - {err}", file=sys.stderr)
        print("Run: python3 scripts/sync-portal-docs.py", file=sys.stderr)
        return 1

    mode = "VERIFIED" if args.verify else "SYNCED & VERIFIED"
    print(
        f"[OK] Portal & README docs {mode} (v{version} | brokers={len(facts['brokers'])} | "
        f"ports={len(facts['ports'])} | bridges={len(facts['bridge_files'])} | "
        f"strategies={facts['strategies_count']}/{facts['specialists_count']} genes | "
        f"aiProviders={len(facts['ai_providers'])})"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
