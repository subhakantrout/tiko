# Tiko — Developer Notes

Tiko is a native Go + MyGo desktop trading charting terminal (`work/` is the Go module root, with the local read-only MT5 bridge in `tools/mt5_bridge/`).

## Fast Commands

```powershell
# Build Windows executable
cd work
go build -ldflags="-H=windowsgui" -o ..\Tiko.exe .

# Run checks & core tests
go vet ./...
go test -count=1 ./lang ./pine ./deriv ./market

# Update Traditional Chinese table after adding UI strings
cd ..
go run tools/hant.go

# Regenerate Pine compatibility doc after touching work/pine/
cd work
go test ./pine -run TestCompatibilityDoc -update-compat

# Run MT5 bridge tests
cd ..\tools\mt5_bridge
.\.venv\Scripts\python.exe test_bridge.py
```

## Key Invariants

1. **Bilingual UI (zh-CN / en / zh-Hant)**: Every user-visible Chinese string goes through `lang.T` or `lang.F` with an English translation in `work/lang/en.go`, followed by `go run tools/hant.go`.
2. **Offline, Deterministic Tests**: Default `go test ./...` must not hit real networks or launch external processes. Live tests require `CANDLE_LIVE=1`.
3. **Read-Only MT5 Guarantee**: `tools/mt5_bridge/mt5_bridge.py` must stay strictly read-only (`test_only_reads` enforces the exact MT5 API allowlist).
4. **Honest Data Badges**: Clearly label `MT5 Exchange` vs `MT5 Tick Proxy` vs `Proxy: XAUUSDT.P` vs estimated liquidation models.
5. **Licenses**: Run `go run tools/licenses.go` after modifying `work/go.mod`.
