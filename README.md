<div align="center">
  <img src="work/assets/icon.png" width="128" alt="Tiko Logo" />
  <h1>Tiko</h1>
  <p><strong>Native desktop trading charts, order-flow suite, universal MetaTrader 5 integration, and Pine Script IDE.</strong></p>
  <p>
    <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?logo=go&logoColor=white" alt="Go" />
    <img src="https://img.shields.io/badge/Platform-Windows-0078D6?logo=windows&logoColor=white" alt="Windows" />
    <img src="https://img.shields.io/badge/MT5-Universal%20Read--Only-22c55e" alt="MT5" />
    <img src="https://img.shields.io/badge/Pine%20Script-v4%20%2F%20v5%20%2F%20v6-f59e0b" alt="Pine Script" />
    <img src="https://img.shields.io/badge/License-MIT-blue" alt="MIT License" />
  </p>
</div>

---

## Highlights

- **Universal MetaTrader 5 Integration (Zero Broker Lock-In)**
  - Works with **any MetaTrader 5 terminal** installed on your PC (XM, IC Markets, Exness, FTMO, Pepperstone, etc.).
  - Just open and sign in to your MT5 terminal, then launch `Tiko.exe` — Tiko automatically starts its hidden, strictly read-only local bridge (`tools/mt5_bridge/mt5_bridge.py`) and attaches to whichever terminal is running.
  - Manage terminals, pick a custom `terminal64.exe`, switch ports, check live broker status, or reconnect right from **Settings › Data source › MetaTrader 5** or the bottom-bar **`MT5`** pill.
  - Real-time **MT5 tick stream** (`copy_ticks_range` / `copy_ticks_from`) unlocking **Footprint, CVD, Session VWAP, Big Trades, and Absorption** with honest source badges (**`MT5 Exchange`** when exchange buy/sell flags exist, **`MT5 Tick Proxy`** for bid/ask tick-rule CFDs).
  - Real-time **MT5 DOM** (`market_book_get`) where your broker publishes depth, cleanly reporting when a broker offers no L2 book.

- **CoinGlass-Style Liquidation Heatmap (`LIQMAP`)**
  - High-contrast 65-step Viridis palette (deep indigo → slate blue → teal → bright green → electric yellow `#fde725`) with vertical ribbon smoothing and configurable noise threshold filtering.
  - Right-gutter inline pool callouts (`price - $X.XXM`), dashed **Max short / Max long liquidation** lines with axis price pills, and detection for major recently swept pools.
  - Switch between **CoinGlass** and **Classic** palettes, toggle level labels, tune max labels, threshold %, brightness %, and window (`12h` / `24h` / `3d` / `7d`).

- **Opt-In Gold Order-Flow Proxy (`XAUUSDT.P`)**
  - When a Gold CFD or futures broker (`MT5:GOLD`, `MT5:XAUUSD*`, `XAUUSD`, `OANDA:XAUUSD`, `FX:XAUUSD`, `CME:GC`, `CME:MGC`, `COMEX:GC`) lacks L2 DOM, OI, or liquidations, optionally stream Binance's **`XAUUSDT.P`** perpetual as a cross-venue proxy — clearly labeled **`Proxy: XAUUSDT.P`**.
  - Toggle in **Settings › Data source › Order-Flow Proxy** or with 1 click inside the **Order Book (`Alt+D`)** panel.

- **Full Docked & Floating Pine Script IDE (`Alt+E`)**
  - Multi-tab editor with live Problems, Console (`log.*`), Reference drawers, starter templates, built-in script viewer/cloner, formatter, completions, hover signatures, Find/Replace, Go to Line, Comment, Fold/Unfold, Word Wrap, and zoom.
  - Supports Pine Script v4/v5/v6 indicators and strategies, `request.security`, UDTs, methods, arrays, matrices, tuples, and more (see [docs/pine-compatibility.md](docs/pine-compatibility.md)).
  - Scripts auto-save and hot-reload from `%APPDATA%\Tiko\indicators\`.

- **Multi-Market Native Charting Terminal**
  - Fast native Go GPU-accelerated UI (`MyGo`, zero Electron/WebView overhead).
  - Supports crypto spot & perpetuals (Binance, Bybit, Gate, Bitget, MEXC, Hyperliquid, Bitstamp), CME futures, US/global equities, FX, indices, and MT5 brokers.
  - Multi-chart layouts, tabs, detached windows, drawing tools, alerts, bar replay, paper trading, strategy tester, L2 Order Book (`Alt+D`), GEX panel, local HTTP API & MCP server.

---

## Quick Start (Windows)

### Running Tiko
1. Open and sign in to **any MetaTrader 5 terminal** on your PC (optional if you only trade crypto/stocks/FX).
2. Double-click **`Tiko.exe`** (keep `Tiko.exe` alongside the `tools/` folder so it finds the local MT5 bridge).
3. Press **`Ctrl+K`** — **`MT5`** sits right at the top of the Exchange dropdown — or click the live **`MT5`** pill on the bottom bar.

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
go test -count=1 ./lang ./pine ./deriv ./market

# Python MT5 bridge tests
cd ..\tools\mt5_bridge
.\.venv\Scripts\python.exe test_bridge.py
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

## Privacy & Safety

- The MT5 bridge (`tools/mt5_bridge/mt5_bridge.py`) is **strictly read-only** and binds only to `127.0.0.1` (verified by `test_only_reads` in [test_bridge.py](tools/mt5_bridge/test_bridge.py)). It never places, modifies, or closes orders and never reads account credentials or balances.
- Order-flow proxies and modeled liquidation heatmaps always display honest source badges (`MT5 Tick Proxy`, `Proxy: XAUUSDT.P`, `Estimated Model`).
- All settings, drawings, notes, and custom Pine scripts stay locally in `%APPDATA%\Tiko\`.

---

## Documentation

- [Pine Script Compatibility Matrix](docs/pine-compatibility.md)
- [MT5 Bridge Reference](tools/mt5_bridge/README.md)
- [Local Agent HTTP / MCP API](docs/agent-api.md)
- [Drawing API Reference](docs/agent-drawing.md)

---

## License

MIT License — see [LICENSE](LICENSE) and [licenses/](licenses/) for full license texts and third-party attributions.
