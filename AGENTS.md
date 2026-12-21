# QuantPulse 脉动量化 — Workspace Mandatory Rules

Whenever modifying code, strategies, brokers, bridges, AI providers, packaging, or docs in `/home/antigravity/quantpulse`:

1. **Always update the HTTP homepage usage & account-connection guide** (`docs/index.html` AND `README.md`):
   - Keep `#quickstart`, `#accounts`, `#ai-brain`, `#faq`, `#downloads`, and `#ota-update` written in **plain, jargon-free beginner Chinese** understandable by total beginners in every market (A-share/HK, US, Forex/Gold, Crypto, AI), keeping advanced CLI flags/ports/protocols tucked inside collapsible `<details>` blocks so beginners are never overwhelmed.
   - Any new/changed broker ID, local bridge port, bridge script filename, double-click launcher, magic number, AI provider, or risk/UI default **must** be updated in `docs/index.html`, `README.md`, and `frontend/src/components/BrokersAndAI.tsx` (`BROKER_SETUP_GUIDES`).
   - Run `python3 scripts/sync-portal-docs.py` (and `--verify`, gated automatically in `scripts/run-regression-suite.sh`).

2. **Always keep GitHub & Google Drive 100% synchronized in-place**:
   - GitHub repo: `ZhifuXue/quantpulse` (`main`), GitHub Pages portal: `https://zhifuxue.github.io/quantpulse/`.
   - Google Drive folder: `13uFeZvwZIYKsNkZW3O8yDGEvyWHZDpvS` (update existing 14 files **in-place** — NEVER create duplicate uploads and NEVER touch unrelated Drive files).
   - Never commit binaries (`*.exe`, `*.dmg`, `*.zip`, `*.tar.gz`, `dist/`) to git.
   - Code / binary release: `bash scripts/sync-all.sh "<commit message>"`
   - Docs-only release: `bash scripts/sync-all.sh --docs-only "<commit message>"`

3. **Keep zero-VPN Mainland China direct routing inviolate**:
   - `tencent` and `ths` feeds and localhost bridge calls MUST stay `Proxy: nil` so domestic users work without VPN.
   - Overseas `proxyUrl` applies only to overseas REST adapters (`binance`, `okx`, `alpaca`).
