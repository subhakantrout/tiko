# Contributing to Tiko

Thanks for your interest in improving Tiko!

## Before Opening a Pull Request

1. Keep changes focused and aligned with Tiko's core markets (**MT5**, **Crypto**, **Perpetuals**, **Commodities**, **Forex**, and **Indian market**).
2. Keep UI strings, docs, and tests in **English**.
3. Keep `tools/mt5_bridge/mt5_bridge.py` **strictly read-only** (`test_only_reads` must pass).
4. Never commit build outputs (`*.exe`), virtual environments (`.venv/`), local state files (`mt5_bridge_state.json`), or secrets.
5. Run checks before submitting:

```powershell
# Go vet & offline tests
cd work
go vet ./...
go test -count=1 ./trading ./pine ./lang ./deriv ./exness ./signalbot ./cmd/pinecheck ./market

# Python MT5 bridge tests
cd ..\tools\mt5_bridge
.\.venv\Scripts\python.exe -m unittest discover -s . -p "test_*.py" -v
```

## Notes

- For Pine Script engine changes, update `work/pine/compat_doc_test.go` and regenerate `docs/pine-compatibility.md` with `go test ./pine -run TestCompatibilityDoc -update-compat`.
- For `work/go.mod` changes, keep bundled notices under `licenses/` up to date (`go run tools/licenses.go`).
- Preserve honest data-source badges (`MT5 Exchange`, `MT5 Tick Proxy`, `Proxy: ...`, `Estimated model`).
