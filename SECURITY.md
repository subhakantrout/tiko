# Security Policy

## Reporting a Vulnerability

If you discover a security issue in Tiko, please **do not** open a public issue with exploit details.

Instead, report it privately via GitHub Security Advisories on [subhakantrout/tiko](https://github.com/subhakantrout/tiko/security/advisories/new) with:
- Steps to reproduce or a minimal proof of concept
- Affected version/commit and OS
- Potential impact

## Security Guarantees

- **MT5 Bridge (`tools/mt5_bridge/mt5_bridge.py`):** Binds strictly to `127.0.0.1`, refuses browser-origin / non-loopback `Host` requests, and is **strictly read-only** (never calls order placement, modification, closing, or account-balance APIs — verified by `test_only_reads`).
- **Local HTTP / MCP API:** Disabled by default (opt-in), binds strictly to `127.0.0.1`, enforces `Origin` / `Sec-Fetch-Site` / `Host` guards, and uses a generated bearer token for MCP and Pine script tools.
- **Outbound Script Imports & Webhooks:** Validated against `http`/`https` schemes and pinned at dial time to block loopback, private, link-local, multicast, unspecified, and CGNAT (`100.64.0.0/10`) addresses.
- **Local Credential Storage:** Uses OS credential storage (Windows DPAPI) when available; never commit secrets, `.venv/`, or `mt5_bridge_state.json`.
