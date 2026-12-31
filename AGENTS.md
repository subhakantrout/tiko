# Tiko — Developer Notes

Tiko is a native Go + MyGo desktop trading charting terminal (`work/` is the Go module root, with the local read-only MT5 bridge in `tools/mt5_bridge/`).

## Fast Commands

```powershell
# Build Windows executable
cd work
go build -ldflags="-H=windowsgui" -o ..\Tiko.exe .

# Run checks & offline tests
go vet ./...
go test -count=1 ./trading ./pine ./lang ./deriv ./exness ./signalbot ./cmd/pinecheck ./market

# Regenerate Pine compatibility doc after touching work/pine/
cd work
go test ./pine -run TestCompatibilityDoc -update-compat

# Run MT5 bridge tests
cd ..\tools\mt5_bridge
.\.venv\Scripts\python.exe -m unittest discover -s . -p "test_*.py" -v
```

## Key Invariants

1. **English-Only UI & Docs**: Keep all UI labels, tooltips, error messages, documentation, and new tests in English (routing UI strings through `lang.T` / `lang.F` where used).
2. **Streamlined Market Scope**: Expose only **MT5**, **Crypto**, **Perpetuals**, **Commodities** (`CME:GC`, `MGC`, `SI`, `CL`, `MCL`, `NG`, `HG`), **Forex** (`FX:*`, `TVC:DXY`), and **Indian market** (`NSE:*`, `BSE:SENSEX`) in Watchlist, Symbol Search, and Settings.
3. **Offline, Deterministic Tests**: Default `go test` runs must not hit real networks or launch external processes. Live tests require `CANDLE_LIVE=1`.
4. **Read-Only MT5 Guarantee**: `tools/mt5_bridge/mt5_bridge.py` must stay strictly read-only (`test_only_reads` enforces the exact MT5 API allowlist).
5. **Honest Data Badges**: Clearly label `MT5 Exchange` vs `MT5 Tick Proxy` vs `Proxy: XAUUSDT.P` / `Proxy: GATE:XAU_USDT.P` vs estimated liquidation models.
6. **Licenses**: Keep [LICENSE](LICENSE) verbatim MIT (`Copyright (c) 2026 Subhakanta Rout`) for GitHub SPDX detection, keep bundled notices under [licenses/](licenses/) (including `licenses/openbar/LICENSE`), and run `go run tools/licenses.go` after modifying `work/go.mod`.
