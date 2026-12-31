# Tiko MT5 Bridge

Localhost read-only bridge serving market data from any MetaTrader 5 terminal running on the same Windows PC to **Tiko**: broker symbols, MT5 candles & timeframes, real-time ticks (Footprint/CVD/SVWAP), and L2 market depth (DOM).

It is **strictly read-only**: it never places, modifies, or closes orders, never reads account balances/credentials, sends nothing off localhost (`127.0.0.1`), and rejects browser-originated requests.

## Automatic Usage (Recommended)

1. Open and sign in to **any MetaTrader 5 terminal** (XM, IC Markets, Exness, FTMO, etc.).
2. Launch **`Tiko.exe`** — Tiko automatically starts this bridge silently in the background using `tools/mt5_bridge/.venv`.
3. Choose **Auto** or a specific `terminal64.exe`, set port, check live broker status, or reconnect under **Settings › Data source › MetaTrader 5**.

## Manual Setup / Development

```powershell
cd tools\mt5_bridge
python -m venv .venv
.\.venv\Scripts\pip install MetaTrader5 aiohttp tzdata
.\.venv\Scripts\python.exe mt5_bridge.py
```

## Endpoints (JSON / WebSocket, UTC Unix ms)

| Endpoint | Description |
| --- | --- |
| `GET /status` | Connected terminal name, company, path, and server time zone (no account info) |
| `GET /symbols` | All broker symbols |
| `GET /symbol?name=` | Single symbol specification |
| `GET /candles?symbol=&tf=M5&to=&count=` | Historical OHLCV bars |
| `GET /ticks?symbol=&from=&to=&count=&skip=` | Historical ticks with `exchange` or `proxy` aggressor classification |
| `GET /book?symbol=` | L2 DOM snapshot (`empty: true` if broker publishes no depth) |
| `WS /ws/bars?symbol=&tf=M5` | Live forming and closed bars |
| `WS /ws/quotes?symbols=A,B` | Live price updates |
| `WS /ws/ticks?symbol=` | Live tick stream |
| `WS /ws/book?symbol=` | Live L2 DOM stream |

## Options

| Flag | Description |
| --- | --- |
| `--port 8766` | Custom listen port (default `8765`; set matching port in Tiko Settings or `TIKO_MT5_URL`) |
| `--terminal "C:\...\terminal64.exe"` | Attach to a specific or portable MT5 terminal |
| `--server-tz auto` | Broker server clock: `auto`, `ny`, `eu`, or fixed UTC offset in hours |

## Tests

```powershell
.\.venv\Scripts\python.exe test_bridge.py
```
