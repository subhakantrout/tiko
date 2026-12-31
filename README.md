<div align="center">
  <img src="work/assets/icon.png" width="128" alt="Tiko Logo" />
  <h1>Tiko</h1>
  <p><strong>Native desktop trading charts, order-flow suite, paper trading, universal MetaTrader 5 integration, and Pine Script IDE.</strong></p>
  <p>
    <a href="https://github.com/subhakantrout/tiko/releases/latest"><img src="https://img.shields.io/github/v/release/subhakantrout/tiko?label=Release&color=22c55e" alt="Latest Release" /></a>
    <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/Platform-Windows-0078D6?logo=windows&logoColor=white" alt="Windows" />
    <img src="https://img.shields.io/badge/MT5-Universal%20Read--Only-22c55e" alt="MT5" />
    <img src="https://img.shields.io/badge/Pine%20Script-v4%20%2F%20v5%20%2F%20v6-f59e0b" alt="Pine Script" />
    <img src="https://img.shields.io/badge/License-MIT-blue" alt="MIT License" />
  </p>
  <p>
    <a href="https://github.com/subhakantrout/tiko/releases/latest"><strong>Download Latest Windows Release (v1.0.0)</strong></a>
  </p>
</div>

---

## Supported Markets (Zero-Config Live Feeds)

Tiko is focused on five core market groups with live keyless data out of the box — no API keys required:

| Market | Symbols / Examples | Live Data Source |
| --- | --- | --- |
| **MetaTrader 5** | Any broker symbol (`MT5:GOLD`, `MT5:EURUSD`, `MT5:BTCUSD`, …) | Local MT5 terminal via read-only bridge |
| **Crypto Spot** | `BYBIT:BTCUSDT`, `BYBIT:ETHUSDT`, `BYBIT:SOLUSDT`, … | Bybit, Gate, Binance, MEXC, Bitget, Bitstamp |
| **Perpetuals** | `GATE:BTC_USDT.P`, `GATE:XAU_USDT.P`, … | Gate, Binance, Bybit, Bitget, MEXC, Hyperliquid |
| **Commodities** | `CME:GC`, `CME:MGC`, `CME:SI`, `CME:CL`, `CME:MCL`, `CME:NG`, `CME:HG` | Yahoo Finance (delayed intraday) |
| **Forex** | `FX:EURUSD`, `FX:GBPUSD`, `FX:USDJPY`, `FX:USDINR`, `TVC:DXY`, … | Yahoo Finance |
| **Indian Market** | `NSE:NIFTY`, `NSE:BANKNIFTY`, `BSE:SENSEX`, `NSE:RELIANCE`, `NSE:TCS`, … | Yahoo Finance |

---

## Highlights

- **Universal MetaTrader 5 Integration (Zero Broker Lock-In)**
  - Works with **any MetaTrader 5 terminal** installed on your PC (XM, IC Markets, Exness, FTMO, Pepperstone, etc.).
  - Open and sign in to your MT5 terminal, then launch `Tiko.exe` — Tiko automatically starts its hidden, strictly read-only local bridge (`tools/mt5_bridge/mt5_bridge.py`) and attaches to the running terminal.
  - Switch terminals, pick a custom `terminal64.exe`, change ports, check live status, or reconnect from **Settings › Data source › MetaTrader 5** or the bottom-bar **`MT5`** pill.
  - Real-time **MT5 tick stream** (`copy_ticks_range` / `copy_ticks_from`) unlocking **Footprint, CVD, Session VWAP, Big Trades, and Absorption** with per-tick classification and honest badges (**`MT5 Exchange`** for real exchange buy/sell flags, **`MT5 Tick Proxy`** for bid/ask tick-rule CFDs).
  - Rich read-only MT5 bar and tick fields (tick volume, real volume, bid/ask, spread) plus refcounted L2 **MT5 DOM** subscriptions (`market_book_get`) where your broker publishes depth.

- **Built-In Paper Trading (No Broker Needed)**
  - Trade any live chart (`MT5`, Crypto, Perpetuals, Commodities, Forex, Indian market) with virtual money, leverage, market/limit/stop orders, SL/TP lines, and equity/performance reporting.
  - Adapts order units, contract multipliers, lot sizes, ticks, and margin calculations to the active symbol and resets stale order inputs when switching markets.

- **CoinGlass-Style Liquidation Heatmap (`LIQMAP`)**
  - High-contrast 65-step Viridis palette (deep indigo → slate blue → teal → green → `#fde725` yellow) with noise threshold filtering and brightness tuning.
  - Right-gutter inline pool callouts (`price - $X.XXM`), dashed **Max short / Max long liquidation** lines with axis price pills, and detection for major recently swept pools.
  - Switch between **CoinGlass** and **Classic** palettes, toggle level labels, tune max labels, threshold %, brightness %, and window (`12h` / `24h` / `3d` / `7d`).

- **Opt-In Gold Order-Flow Proxy (Binance → Gate Failover)**
  - When a Gold CFD or futures symbol (`MT5:GOLD`, `MT5:XAUUSD*`, `FX:XAUUSD`, `CME:GC`, `CME:MGC`, `COMEX:GC`) lacks L2 DOM, OI, or liquidations, optionally stream Binance **`XAUUSDT.P`** with automatic failover to Gate **`GATE:XAU_USDT.P`** (and automatic recovery probing after transient outages).
  - Clearly displays the active proxy badge (`Proxy: XAUUSDT.P` or `Proxy: GATE:XAU_USDT.P`). Configure in **Settings › Data source › MetaTrader 5** or toggle from the **Order Book (`Alt+D`)** panel.

- **Full Docked & Floating Pine Script IDE (`Alt+E`)**
  - Multi-tab editor with live Problems, Console (`log.*`), Reference drawers, starter templates, built-in script viewer/cloner, formatter, completions, hover signatures, Find/Replace, Go to Line, Comment, Fold/Unfold, Word Wrap, and zoom.
  - Supports Pine Script v4/v5/v6 indicators and strategies, `request.security`, UDTs, methods, arrays, matrices, tuples, and more (see [docs/pine-compatibility.md](docs/pine-compatibility.md)).
  - Scripts auto-save and hot-reload from `%APPDATA%\Tiko\indicators\`.

- **Tuned Native GPU Charting Terminal**
  - Fast native Go GPU-accelerated UI (`MyGo`, zero Electron/WebView overhead) with persistent dark slate chrome (theme changes apply strictly to the chart canvas while sidebars, toolbars, window controls, and dialogs remain crisp dark slate).
  - Optimized order-flow hot paths: cached footprint level/POC aggregation, monotonic trade/island fast paths, reusable `wallScratch`/`depthScratch` buffers across L2 book and heatmap pipelines, reused absorption maps, and overlap-safe monotonic `LIQMAP` rendering.
  - Multi-chart layouts, tabs, detached windows, drawing tools, alerts, bar replay, strategy tester, L2 Order Book (`Alt+D`), GEX panel, local loopback HTTP API, and MCP server.

---

## Quick Start (Windows)

### Download & Run
1. Download **`Tiko-v1.0.0-windows-amd64.zip`** from the [latest release](https://github.com/subhakantrout/tiko/releases/latest) and extract it to a folder.
2. *(Optional for MT5 symbols)* Open and sign in to **any MetaTrader 5 terminal** on your PC. Crypto, perpetuals, commodities, forex, and Indian market feeds work immediately without MT5 or API keys.
3. Double-click **`Tiko.exe`** (keep `Tiko.exe` alongside `tools/` and `licenses/`).
4. Press **`Ctrl+K`** — **`MT5`** sits at the top of the Exchange dropdown — or click the live **`MT5`** pill on the bottom bar.

### Building From Source

Prerequisites:
- **Go 1.27+**
- **Python 3.10+** (with `MetaTrader5`, `aiohttp`, `tzdata` inside `tools/mt5_bridge/.venv` for MT5 integration)

```powershell
# 1. Set up the read-only MT5 bridge virtual environment
cd tools\mt5_bridge
python -m venv .venv
.\.venv\Scripts\pip install MetaTrader5 aiohttp tzdata
cd ..\..

# 2. (Optional) Regenerate Windows icon & version metadata
go install github.com/tc-hib/go-winres@latest
cd work
go-winres simply --arch amd64 --icon assets/icon.png --manifest gui `
  --product-name Tiko --file-description "Tiko Trading Charts" `
  --product-version 1.0.0 --file-version 1.0.0 --original-filename Tiko.exe

# 3. Build Tiko.exe
go build -ldflags="-H=windowsgui" -o ..\Tiko.exe .
```

### Running Tests

```powershell
# Go vet & offline unit tests
cd work
go vet ./...
go test -count=1 ./trading ./pine ./lang ./deriv ./exness ./signalbot ./cmd/pinecheck ./market

# Python MT5 bridge tests
cd ..\tools\mt5_bridge
.\.venv\Scripts\python.exe -m unittest discover -s . -p "test_*.py" -v
```

---

## Keyboard Shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl+K` | Symbol Search (`MT5` pinned at top under **All**) |
| `Alt+E` | Toggle Pine Script IDE |
| `Alt+D` | Toggle L2 Order Book & Depth Curve |
| `Ctrl+Z` / `Ctrl+Y` | Undo / Redo drawings |

---

## Security & Privacy

- **Strictly read-only MT5 bridge:** `tools/mt5_bridge/mt5_bridge.py` binds strictly to `127.0.0.1` and never places, modifies, or closes orders or reads account credentials/balances (enforced by `test_only_reads` in [test_bridge.py](tools/mt5_bridge/test_bridge.py)).
- **Hardened networking & storage:** Outbound script URL imports and alert webhooks use DNS-rebinding-pinned IP checks (blocking loopback, private, link-local, multicast, unspecified, and CGNAT `100.64.0.0/10`); HTTP response bodies are size-bounded; the local AI/MCP API binds strictly to `127.0.0.1` with `Host`/origin checks; credentials use Windows DPAPI where available; cache filenames sanitize `:` and Windows reserved device names are rejected.
- **Honest source labels:** Proxied and modeled order-flow views always badge their source (`MT5 Exchange`, `MT5 Tick Proxy`, `Proxy: XAUUSDT.P`, `Proxy: GATE:XAU_USDT.P`, `Estimated model`).
- **Local-first data:** Settings, drawings, notes, and custom Pine scripts live in `%APPDATA%\Tiko\`.

See [SECURITY.md](SECURITY.md) for reporting vulnerabilities.

---

## Documentation

- [Pine Script Compatibility Matrix](docs/pine-compatibility.md)
- [MT5 Bridge Reference](tools/mt5_bridge/README.md)
- [Local Agent HTTP / MCP API](docs/agent-api.md)
- [Drawing API Reference](docs/agent-drawing.md)
- [Contributing Guide](CONTRIBUTING.md)

---

## License & Third-Party Notices

Licensed under the [MIT License](LICENSE) — Copyright (c) 2026 Subhakanta Rout.

Third-party libraries and upstream MIT notices (including [licenses/openbar/LICENSE](licenses/openbar/LICENSE)) are bundled in [licenses/](licenses/) — see [licenses/README.txt](licenses/README.txt).
