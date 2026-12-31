#!/usr/bin/env python3
"""Tiko MT5 bridge: serves a running MetaTrader 5 terminal's market data on localhost.

Windows only (the MetaTrader5 package talks to the terminal installed on the same PC).
Read-only: it never places, changes or closes an order.

    pip install MetaTrader5 aiohttp tzdata
    python mt5_bridge.py                      # http://127.0.0.1:8765
    python mt5_bridge.py --terminal "C:\\Program Files\\MetaTrader 5\\terminal64.exe"

Endpoints (JSON; times are Unix milliseconds in UTC):
    GET /symbols                             every symbol the server has
    GET /symbol?name=EURUSD                  one symbol
    GET /candles?symbol=&tf=M5&to=&count=    bars opening at or before `to` (newest when omitted)
    GET /ticks?symbol=&from=&to=&count=&skip= recent ticks (UTC ms) with exchange or tick-rule side
    GET /book?symbol=                        current L2 depth snapshot (empty when broker has no DOM)
    WS  /ws/bars?symbol=&tf=M5               the forming bar, and each bar as it closes
    WS  /ws/quotes?symbols=A,B,C             price changes: {"s","p","o","t"}
    WS  /ws/ticks?symbol=                    live ticks: {"id","t","p","q","b","m"}
    WS  /ws/book?symbol=                     live L2 depth: {"bids","asks","t","empty"}
"""
import argparse
import asyncio
import json
import os
import sys
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
from zoneinfo import ZoneInfo

import MetaTrader5 as mt5
from aiohttp import web

TF_NAMES = ["M1", "M2", "M3", "M4", "M5", "M6", "M10", "M12", "M15", "M20", "M30",
            "H1", "H2", "H3", "H4", "H6", "H8", "H12", "D1", "W1", "MN1"]
TF = {n: getattr(mt5, "TIMEFRAME_" + n) for n in TF_NAMES}
MAX_PAGE = 5000
MAX_TICKS = 5000
TICK_FLAG_BUY = getattr(mt5, "TICK_FLAG_BUY", 32)
TICK_FLAG_SELL = getattr(mt5, "TICK_FLAG_SELL", 64)
COPY_TICKS_ALL = getattr(mt5, "COPY_TICKS_ALL", -1)
BOOK_TYPE_SELL = getattr(mt5, "BOOK_TYPE_SELL", 1)
BOOK_TYPE_BUY = getattr(mt5, "BOOK_TYPE_BUY", 2)
BOOK_TYPE_SELL_MARKET = getattr(mt5, "BOOK_TYPE_SELL_MARKET", 3)
BOOK_TYPE_BUY_MARKET = getattr(mt5, "BOOK_TYPE_BUY_MARKET", 4)
STATE_FILE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "mt5_bridge_state.json")

# One thread talks to the terminal, so its calls never overlap.
EXEC = ThreadPoolExecutor(max_workers=1)


async def on_mt5(fn, *args):
    return await asyncio.get_running_loop().run_in_executor(EXEC, lambda: fn(*args))


class BridgeError(Exception):
    def __init__(self, text, status=502):
        super().__init__(text)
        self.status = status


class Clock:
    """MT5 stamps bars and ticks in the broker's server time, written as if it were UTC.

    mode "ny":    the usual forex broker, whose day turns at 17:00 New York (UTC+2, UTC+3 in US summer)
    mode "eu":    Eastern European time (UTC+2, UTC+3 in European summer, which starts and ends on other days)
    mode "fixed": a constant offset in seconds (a broker on UTC, or one that ignores daylight saving)
    """
    ZONES = {"ny": (ZoneInfo("America/New_York"), 7 * 3600), "eu": (ZoneInfo("Europe/Athens"), 0)}

    def __init__(self, mode, fixed=0):
        self.mode, self.fixed = mode, fixed

    def __eq__(self, other):
        return isinstance(other, Clock) and (self.mode, self.fixed) == (other.mode, other.fixed)

    def offset(self, utc):
        if self.mode == "fixed":
            return self.fixed
        zone, ahead = self.ZONES[self.mode]
        return datetime.fromtimestamp(utc, zone).utcoffset().total_seconds() + ahead

    def to_utc(self, server_ts):
        if self.mode == "fixed":
            return server_ts - self.fixed
        for off in (3 * 3600, 2 * 3600):  # summer first
            if self.offset(server_ts - off) == off:
                return server_ts - off
        return server_ts - 2 * 3600  # the hour the clocks skip in spring

    def to_server(self, utc):
        return utc + self.offset(utc)

    def __str__(self):
        if self.mode == "fixed":
            return "UTC%+g" % (self.fixed / 3600)
        return "UTC+2/+3 with %s daylight saving" % {"ny": "US", "eu": "European"}[self.mode]


CLOCKS = {"ny": Clock("ny"), "eu": Clock("eu")}
CLOCK = CLOCKS["ny"]


def newest_tick(names):
    """The time of the last price in Market Watch, server time."""
    ticks = (mt5.symbol_info_tick(n) for n in names)
    return max((t.time_msc / 1000 for t in ticks if t), default=0)


async def measure_offset(timeout=15, settle=3):
    """The server's offset from UTC, read off prices as they come; None when none do (markets are shut).

    A last price may be hours old, or be loading as the terminal connects. Live ones move on
    as fast as this computer's clock, for at least settle seconds.
    """
    names = [s.name for s in await on_mt5(mt5.symbols_get) or () if s.visible]
    end = time.time() + timeout
    last, start = await on_mt5(newest_tick, names), None
    while time.time() < end:
        await asyncio.sleep(0.05)
        tick = await on_mt5(newest_tick, names)
        if tick <= last:
            continue
        last, now = tick, time.time()
        if start and abs((tick - start[0]) - (now - start[1])) > 2:
            start = None
        start = start or (tick, now)
        if now - start[1] >= settle:
            off = round((tick - now) / 1800) * 1800
            # Further from a half hour than that, this computer's clock is wrong.
            return off if abs(tick - now - off) <= 300 and abs(off) <= 14 * 3600 else None
    return None


def pick_clock(offset, current, now):
    """The clock that reads offset now: the current one if it still does."""
    for c in (current, *CLOCKS.values()):
        if c and c.offset(now) == offset:
            return c
    return Clock("fixed", offset)


def load_state():
    try:
        with open(STATE_FILE) as f:
            d = json.load(f)
        return Clock(d["mode"], d["fixed"])
    except (OSError, ValueError, KeyError):
        return None


def save_state(c):
    try:
        d = os.path.dirname(os.path.abspath(STATE_FILE))
        os.makedirs(d, exist_ok=True)
        fd, tmp = tempfile.mkstemp(prefix=".mt5-state-", suffix=".tmp", dir=d)
        try:
            with os.fdopen(fd, "w", encoding="utf-8") as f:
                json.dump({"mode": c.mode, "fixed": c.fixed}, f)
            os.replace(tmp, STATE_FILE)
        except Exception:
            try:
                os.remove(tmp)
            except OSError:
                pass
            raise
    except OSError:
        pass


async def refresh_clock():
    """Reads the server's offset while markets are open; False, keeping the clock there is, while they are shut."""
    global CLOCK
    off = await measure_offset()
    if off is None:
        return False
    c = pick_clock(off, CLOCK, time.time())
    if c != CLOCK:
        CLOCK = c
        print("server time: %s" % c)
    save_state(c)
    return True


async def keep_clock():
    while True:
        await asyncio.sleep(300)
        await refresh_clock()


def last_error():
    code, text = mt5.last_error()
    return "%s (%s)" % (text, code)


def info_json(i):
    return {
        "name": i.name,
        "description": i.description,
        "path": i.path,
        "digits": i.digits,
        "tick_size": i.trade_tick_size or i.point,
        "quote": i.currency_profit,
        "contract_size": float(getattr(i, "trade_contract_size", 0) or 0),
        "volume_min": float(getattr(i, "volume_min", 0) or 0),
        "volume_step": float(getattr(i, "volume_step", 0) or 0),
        "point": float(getattr(i, "point", 0) or 0),
        "spread": int(getattr(i, "spread", 0) or 0),
    }


def ensure_symbol(name):
    """Puts a symbol in Market Watch, where the terminal keeps its history and quotes."""
    info = mt5.symbol_info(name)
    if info is None:
        raise BridgeError("unknown symbol %s" % name, 404)
    if not info.visible and not mt5.symbol_select(name, True):
        raise BridgeError("cannot add %s to Market Watch: %s" % (name, last_error()))


def bar_json(r):
    names = r.dtype.names if hasattr(r, "dtype") and r.dtype and r.dtype.names else ()
    tv = int(r["tick_volume"]) if "tick_volume" in names else 0
    rv = float(r["real_volume"]) if "real_volume" in names else 0.0
    vol = rv if rv > 0 else float(tv)
    out = {"t": int(CLOCK.to_utc(int(r["time"])) * 1000), "o": float(r["open"]), "h": float(r["high"]),
           "l": float(r["low"]), "c": float(r["close"]), "v": vol, "tv": tv}
    if rv > 0:
        out["rv"] = rv
    if "spread" in names:
        out["sp"] = int(r["spread"])
    return out


def fetch_rates(name, tf, to_ms, count):
    ensure_symbol(name)
    if to_ms is None:
        return mt5.copy_rates_from_pos(name, tf, 0, count)
    when = datetime.fromtimestamp(CLOCK.to_server(to_ms / 1000), tz=timezone.utc)
    return mt5.copy_rates_from(name, tf, when, count)


def _tick_field(row, name, default=0.0):
    try:
        if hasattr(row, "dtype") and row.dtype.names and name in row.dtype.names:
            return row[name]
    except Exception:
        pass
    return getattr(row, name, default)


def classify_ticks(rows, last_price=0.0, last_buy=True, last_mid=0.0, last_bid=0.0, last_ask=0.0):
    """Turn MT5 ticks into (list_of_dicts, mode, last_price, last_buy).

    Tier classification (strictly read-only):
      1. Exchange prints with TICK_FLAG_BUY/SELL + last + volume -> exact side ("exchange").
      2. Last-price ticks without buy/sell flags -> Lee-Ready quote rule (last vs ask/bid/mid)
         with uptick/downtick fallback; marked "exchange" when real volume > 0, else "proxy".
      3. OTC CFD/FX quote-only ticks (last == 0, bid/ask only) -> midpoint Δmid first, then
         asymmetric BBO lifting/hitting rule, filtering pure symmetric spread twitches when
         volume is zero so spread widening never pollutes delta ("proxy").
    """
    out = []
    saw_exchange = False
    prev_ms = -1
    seq = 0
    if rows is None or len(rows) == 0:
        return out, "proxy", last_price, last_buy
    for r in rows:
        srv_ms = int(_tick_field(r, "time_msc", 0))
        if srv_ms <= 0:
            srv_ms = int(_tick_field(r, "time", 0)) * 1000
        utc_ms = int(CLOCK.to_utc(srv_ms / 1000.0) * 1000.0)
        if utc_ms == prev_ms:
            seq += 1
        else:
            prev_ms, seq = utc_ms, 0
        flags = int(_tick_field(r, "flags", 0))
        last = float(_tick_field(r, "last", 0.0))
        bid = float(_tick_field(r, "bid", 0.0))
        ask = float(_tick_field(r, "ask", 0.0))
        vreal = float(_tick_field(r, "volume_real", 0.0))
        vol = float(_tick_field(r, "volume", 0.0))
        has_real_vol = (vreal > 0 or vol > 0)
        has_bbo = (bid > 0 and ask >= bid)
        mid = (bid + ask) * 0.5 if has_bbo else 0.0
        is_ex_buy = bool(flags & TICK_FLAG_BUY)
        is_ex_sell = bool(flags & TICK_FLAG_SELL)
        if last > 0 and (is_ex_buy or is_ex_sell) and has_real_vol:
            price = last
            qty = vreal if vreal > 0 else vol
            buy = is_ex_buy and not is_ex_sell
            tick_mode = "exchange"
            saw_exchange = True
        elif last > 0 and has_bbo:
            # Lee-Ready quote rule: compare trade print to prevailing BBO/mid.
            price = last
            qty = vreal if vreal > 0 else (vol if vol > 0 else 1.0)
            if last >= ask:
                buy = True
            elif last <= bid:
                buy = False
            elif last > mid:
                buy = True
            elif last < mid:
                buy = False
            elif last_price > 0 and last != last_price:
                buy = last > last_price
            else:
                buy = last_buy
            tick_mode = "exchange" if has_real_vol else "proxy"
            if has_real_vol:
                saw_exchange = True
        else:
            # OTC CFD/FX quote-only tick: use midpoint / asymmetric BBO shift.
            price = bid if bid > 0 else (last if last > 0 else ask)
            if price <= 0:
                continue
            if has_bbo and last_bid > 0 and last_ask > 0 and not has_real_vol:
                # Filter pure symmetric spread widening/narrowing with unchanged mid.
                if abs(mid - last_mid) <= 1e-12 and bid != last_bid and ask != last_ask:
                    if (bid < last_bid and ask > last_ask) or (bid > last_bid and ask < last_ask):
                        last_bid, last_ask, last_mid = bid, ask, mid
                        continue
            qty = vreal if vreal > 0 else (vol if vol > 0 else 1.0)
            if has_bbo and last_mid > 0:
                if mid > last_mid + 1e-12:
                    last_buy = True
                elif mid < last_mid - 1e-12:
                    last_buy = False
                elif ask > last_ask and bid >= last_bid:
                    last_buy = True
                elif bid < last_bid and ask <= last_ask:
                    last_buy = False
            elif last_price > 0:
                if price > last_price:
                    last_buy = True
                elif price < last_price:
                    last_buy = False
            buy = last_buy
            tick_mode = "proxy"
        last_price = price
        last_buy = buy
        if has_bbo:
            last_bid, last_ask, last_mid = bid, ask, mid
        tid = utc_ms * 1000 + seq
        rec = {"id": tid, "t": utc_ms, "p": price, "q": qty, "b": buy, "m": tick_mode}
        if has_bbo:
            rec["bid"] = bid
            rec["ask"] = ask
            rec["sp"] = round(ask - bid, 8)
        out.append(rec)
    return out, ("exchange" if saw_exchange else "proxy"), last_price, last_buy


def fetch_ticks_range(name, from_ms, to_ms):
    ensure_symbol(name)
    start = datetime.fromtimestamp(CLOCK.to_server(from_ms / 1000.0), tz=timezone.utc)
    end = datetime.fromtimestamp(CLOCK.to_server(to_ms / 1000.0), tz=timezone.utc)
    if hasattr(mt5, "copy_ticks_range"):
        return mt5.copy_ticks_range(name, start, end, COPY_TICKS_ALL)
    return None


def fetch_ticks_from(name, from_ms, count):
    ensure_symbol(name)
    start = datetime.fromtimestamp(CLOCK.to_server(from_ms / 1000.0), tz=timezone.utc)
    if hasattr(mt5, "copy_ticks_from"):
        return mt5.copy_ticks_from(name, start, count, COPY_TICKS_ALL)
    return None


def read_book(name):
    ensure_symbol(name)
    if not hasattr(mt5, "market_book_get"):
        return [], [], int(time.time() * 1000), True
    items = mt5.market_book_get(name)
    bids, asks = [], []
    if items:
        for it in items:
            price = float(getattr(it, "price", 0.0))
            vol = float(getattr(it, "volume_dbl", 0.0) or getattr(it, "volume", 0.0))
            if price <= 0 or vol <= 0:
                continue
            typ = getattr(it, "type", 0)
            if typ in (BOOK_TYPE_SELL, BOOK_TYPE_SELL_MARKET):
                asks.append([price, vol])
            elif typ in (BOOK_TYPE_BUY, BOOK_TYPE_BUY_MARKET):
                bids.append([price, vol])
    bids.sort(key=lambda x: x[0], reverse=True)
    asks.sort(key=lambda x: x[0])
    return bids, asks, int(time.time() * 1000), (len(bids) == 0 and len(asks) == 0)


# --- HTTP ---------------------------------------------------------------

# Refcounted on the single EXEC thread so concurrent /book and /ws/book callers
# never release another live subscriber's DOM feed.
BOOK_REFS = {}


def book_acquire(name):
    ensure_symbol(name)
    if not hasattr(mt5, "market_book_add"):
        return False
    cnt = BOOK_REFS.get(name, 0)
    if cnt > 0:
        BOOK_REFS[name] = cnt + 1
        return True
    if bool(mt5.market_book_add(name)):
        BOOK_REFS[name] = 1
        return True
    return False


def book_release(name):
    cnt = BOOK_REFS.get(name, 0)
    if cnt <= 0:
        return
    if cnt == 1:
        BOOK_REFS.pop(name, None)
        if hasattr(mt5, "market_book_release"):
            mt5.market_book_release(name)
    else:
        BOOK_REFS[name] = cnt - 1


def _host_only(host):
    host = (host or "").strip().lower()
    if host.startswith("["):
        end = host.find("]")
        return host[1:end] if end != -1 else host
    return host.partition(":")[0]


def from_web_page(request):
    """Whether a browser sent this for a page: a request of its own (Origin), an image or a
    script (Sec-Fetch-Site), or one to a name the page's owner pointed at this computer (Host)."""
    return ("Origin" in request.headers or request.headers.get("Sec-Fetch-Site", "none") != "none"
            or _host_only(request.host) not in ("127.0.0.1", "localhost", "::1"))


@web.middleware
async def guard(request, handler):
    if from_web_page(request):
        return web.json_response({"error": "web pages may not read this"}, status=403)
    try:
        return await handler(request)
    except BridgeError as e:
        return web.json_response({"error": str(e)}, status=e.status)
    except (KeyError, ValueError) as e:
        return web.json_response({"error": "bad request: %s" % e}, status=400)


async def symbols(request):
    got = await on_mt5(mt5.symbols_get)
    if got is None:
        raise BridgeError("terminal has no symbols: %s" % last_error())
    return web.json_response({"symbols": [info_json(i) for i in got]})


async def symbol(request):
    name = request.query["name"]
    info = await on_mt5(mt5.symbol_info, name)
    if info is None:
        raise BridgeError("unknown symbol %s" % name, 404)
    return web.json_response(info_json(info))


async def candles(request):
    q = request.query
    name, tf = q["symbol"], q["tf"]
    if tf not in TF:
        raise BridgeError("unknown timeframe %s" % tf, 400)
    count = min(max(int(q.get("count", 1000)), 1), MAX_PAGE)
    to_ms = int(q["to"]) if q.get("to") else None
    rows = None
    for _ in range(12):  # a symbol just added to Market Watch loads its history a moment
        rows = await on_mt5(fetch_rates, name, TF[tf], to_ms, count)
        if rows is not None and len(rows) > 0:
            break
        await asyncio.sleep(0.25)
    if rows is None:
        raise BridgeError("no candles for %s: %s" % (name, last_error()))
    return web.json_response({"candles": [bar_json(r) for r in rows]})


async def ticks(request):
    q = request.query
    name = q["symbol"]
    count = min(max(int(q.get("count", 1000)), 1), MAX_TICKS)
    skip = max(int(q.get("skip", 0)), 0)
    now_ms = int(time.time() * 1000)
    to_ms = int(q["to"]) if q.get("to") else now_ms + 1000
    from_ms = int(q["from"]) if q.get("from") else to_ms - 15 * 60 * 1000
    if from_ms < 0:
        from_ms = 0
    if q.get("to"):
        rows = await on_mt5(fetch_ticks_range, name, from_ms, to_ms)
        parsed, mode, _, _ = classify_ticks(rows)
        # Filter strictly < to_ms to match [from, to) contract.
        parsed = [t for t in parsed if t["t"] < to_ms]
        end_idx = max(0, len(parsed) - skip)
        start_idx = max(0, end_idx - count)
        page = parsed[start_idx:end_idx]
        more = start_idx > 0
        return web.json_response({"ticks": page, "more": more, "mode": mode})
    rows = await on_mt5(fetch_ticks_from, name, from_ms, count)
    parsed, mode, _, _ = classify_ticks(rows)
    return web.json_response({"ticks": parsed[:count], "more": len(parsed) >= count, "mode": mode})


async def book_snapshot(request):
    name = request.query["symbol"]
    added = False
    try:
        added = await on_mt5(book_acquire, name)
        bids, asks, ts, empty = await on_mt5(read_book, name)
        return web.json_response({"bids": bids, "asks": asks, "t": ts, "empty": empty})
    finally:
        if added:
            await on_mt5(book_release, name)


# --- WebSockets ---------------------------------------------------------

async def drain(ws):
    async for _ in ws:  # reading is what notices the client has left
        pass


def bar_key(r):
    names = r.dtype.names if hasattr(r, "dtype") and r.dtype and r.dtype.names else ()
    rv = float(r["real_volume"]) if "real_volume" in names else 0.0
    sp = int(r["spread"]) if "spread" in names else 0
    return (float(r["open"]), float(r["high"]), float(r["low"]), float(r["close"]), int(r["tick_volume"]), rv, sp)


async def ws_bars(request):
    name, tf = request.query["symbol"], request.query["tf"]
    ws = web.WebSocketResponse(heartbeat=20)
    await ws.prepare(request)
    reader = asyncio.create_task(drain(ws))
    try:
        if tf not in TF:
            raise BridgeError("unknown timeframe %s" % tf, 400)
        await on_mt5(ensure_symbol, name)
        last_t, last_key, clock = None, None, CLOCK
        while not ws.closed and CLOCK is clock:  # ends for Tiko to ask for the bars again
            rows = await on_mt5(mt5.copy_rates_from_pos, name, TF[tf], 0, 2)
            if rows is not None and len(rows):
                cur = rows[-1]
                t = int(cur["time"])
                if last_t is not None and t != last_t:  # a new bar opened: the old one is final
                    prev = [r for r in rows if int(r["time"]) == last_t]
                    if not prev:  # more than a bar went by, the computer asleep
                        break
                    await ws.send_json({**bar_json(prev[0]), "closed": True, "at": int(time.time() * 1000)})
                    last_key = None
                if bar_key(cur) != last_key:
                    await ws.send_json({**bar_json(cur), "closed": False, "at": int(time.time() * 1000)})
                    last_key = bar_key(cur)
                last_t = t
            await asyncio.sleep(0.1)
    except BridgeError as e:
        if not ws.closed:
            await ws.send_json({"error": str(e)})
    except (ConnectionResetError, asyncio.CancelledError):
        pass
    finally:
        reader.cancel()
        await ws.close()
    return ws


def poll_quotes(names, last, opens):
    """One pass over the symbols: those whose price moved since the last pass."""
    out, now = [], time.time()
    for n in names:
        t = mt5.symbol_info_tick(n)
        if t is None:
            continue
        price = t.bid if t.bid > 0 else t.last
        if price <= 0 or last.get(n) == price:
            continue
        last[n] = price
        o = opens.get(n)
        if o is None or now - o[1] > 60:  # the day's open, read again each minute
            d = mt5.copy_rates_from_pos(n, TF["D1"], 0, 1)
            o = (float(d[0]["open"]) if d is not None and len(d) else 0.0, now)
            opens[n] = o
        out.append({"s": n, "p": price, "o": o[0], "t": int(CLOCK.to_utc(t.time_msc / 1000) * 1000)})
    return out


def select_all(names):
    bad = []
    for n in names:
        try:
            ensure_symbol(n)
        except BridgeError:
            bad.append(n)
    return bad


async def ws_quotes(request):
    names = [s for s in request.query.get("symbols", "").split(",") if s]
    ws = web.WebSocketResponse(heartbeat=20)
    await ws.prepare(request)
    if not names:
        await ws.close()
        return ws
    reader = asyncio.create_task(drain(ws))
    try:
        bad = await on_mt5(select_all, names)
        names = [n for n in names if n not in bad]
        if not names:
            return ws
        last, opens = {}, {}
        while not ws.closed:
            for q in await on_mt5(poll_quotes, names, last, opens):
                await ws.send_json(q)
            await asyncio.sleep(0.1)
    except (ConnectionResetError, asyncio.CancelledError):
        pass
    finally:
        reader.cancel()
        await ws.close()
    return ws


async def ws_ticks(request):
    name = request.query["symbol"]
    ws = web.WebSocketResponse(heartbeat=20)
    await ws.prepare(request)
    reader = asyncio.create_task(drain(ws))
    try:
        await on_mt5(ensure_symbol, name)
        # Anchor at the newest tick so live ticks stream forward cleanly.
        now_ms = int(time.time() * 1000)
        cursor_ms = now_ms - 60000
        last_price, last_buy = 0.0, True
        seen_ids = set()
        sent_anchor = False
        while not ws.closed:
            rows = await on_mt5(fetch_ticks_from, name, cursor_ms, MAX_TICKS)
            parsed, _, last_price, last_buy = classify_ticks(rows, last_price, last_buy)
            if parsed:
                if not sent_anchor:
                    # Emit just the newest tick first so backfill anchors at now.
                    newest = parsed[-1]
                    await ws.send_json(newest)
                    seen_ids = {t["id"] for t in parsed}
                    cursor_ms = max(cursor_ms, newest["t"] - 1000)
                    sent_anchor = True
                else:
                    newest_ms = cursor_ms
                    fresh = []
                    for t in parsed:
                        if t["t"] > newest_ms:
                            newest_ms = t["t"]
                        if t["id"] not in seen_ids:
                            fresh.append(t)
                    if len(seen_ids) > 2000:
                        seen_ids = {t["id"] for t in parsed[-500:]}
                    for t in fresh:
                        seen_ids.add(t["id"])
                        await ws.send_json(t)
                    cursor_ms = max(cursor_ms, newest_ms - 1000)
            await asyncio.sleep(0.15)
    except BridgeError as e:
        if not ws.closed:
            await ws.send_json({"error": str(e)})
    except (ConnectionResetError, asyncio.CancelledError):
        pass
    finally:
        reader.cancel()
        await ws.close()
    return ws


async def ws_book(request):
    name = request.query["symbol"]
    ws = web.WebSocketResponse(heartbeat=20)
    await ws.prepare(request)
    reader = asyncio.create_task(drain(ws))
    added = False
    try:
        added = await on_mt5(book_acquire, name)
        last_key = None
        empty_sent = False
        empty_polls = 0
        while not ws.closed:
            bids, asks, ts, empty = await on_mt5(read_book, name)
            if empty:
                empty_polls += 1
                if not empty_sent and empty_polls >= 4:
                    await ws.send_json({"bids": [], "asks": [], "t": ts, "empty": True})
                    empty_sent = True
            else:
                empty_polls = 0
                empty_sent = False
                key = (tuple(map(tuple, bids[:50])), tuple(map(tuple, asks[:50])))
                if key != last_key:
                    last_key = key
                    await ws.send_json({"bids": bids, "asks": asks, "t": ts, "empty": False})
            await asyncio.sleep(0.25)
    except BridgeError as e:
        if not ws.closed:
            await ws.send_json({"error": str(e)})
    except (ConnectionResetError, asyncio.CancelledError):
        pass
    finally:
        if added:
            await on_mt5(book_release, name)
        reader.cancel()
        await ws.close()
    return ws


# --- main ---------------------------------------------------------------

async def status(req):
    info = await on_mt5(mt5.terminal_info)
    if not info:
        raise BridgeError("MT5 terminal not connected", 503)
    return web.json_response({
        "ok": True,
        "connected": bool(getattr(info, "connected", True)),
        "name": getattr(info, "name", "") or "",
        "company": getattr(info, "company", "") or "",
        "path": getattr(info, "path", "") or "",
        "server_tz": str(CLOCK),
    })


def make_app():
    app = web.Application(middlewares=[guard])
    app.add_routes([
        web.get("/status", status),
        web.get("/symbols", symbols), web.get("/symbol", symbol), web.get("/candles", candles),
        web.get("/ticks", ticks), web.get("/book", book_snapshot),
        web.get("/ws/bars", ws_bars), web.get("/ws/quotes", ws_quotes),
        web.get("/ws/ticks", ws_ticks), web.get("/ws/book", ws_book),
    ])
    return app


async def terminal_closed(every=5):
    """Waits until the terminal no longer answers, three times in a row: it may be slow once."""
    misses = 0
    while misses < 3:
        await asyncio.sleep(every)
        misses = 0 if await on_mt5(mt5.terminal_info) else misses + 1


async def run(port, auto):
    clock_task = None
    if auto:
        print("reading the broker's server time off live prices...")
        if not await refresh_clock():
            print("no live prices (markets are shut?): taking the server time as %s; --server-tz sets another" % CLOCK)
        clock_task = asyncio.create_task(keep_clock())
    runner = web.AppRunner(make_app())
    await runner.setup()
    try:
        await web.TCPSite(runner, "127.0.0.1", port).start()
        print("Tiko MT5 bridge on http://127.0.0.1:%d  (server time: %s)" % (port, CLOCK))
        await terminal_closed()
        sys.exit("The MT5 terminal closed. Open it, log in, then start the bridge again.")
    finally:
        if clock_task is not None:
            clock_task.cancel()
        await runner.cleanup()


def server_tz(text):
    if text == "auto":
        return None
    return CLOCKS.get(text) or Clock("fixed", float(text) * 3600)


def main():
    global CLOCK
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--port", type=int, default=8765)
    p.add_argument("--terminal", help="path to terminal64.exe, for a portable or second terminal")
    p.add_argument("--server-tz", default="auto", type=server_tz,
                   help='the broker\'s server time: "auto", "ny" (UTC+2/+3 with US daylight saving), '
                        '"eu" (UTC+2/+3 with European daylight saving), or hours from UTC like "3" or "0"')
    args = p.parse_args()
    if not (mt5.initialize(args.terminal) if args.terminal else mt5.initialize()):
        sys.exit("cannot start MT5: %s\nOpen the terminal, log in to an account, then try again." % last_error())
    CLOCK = args.server_tz or load_state() or CLOCK
    try:
        asyncio.run(run(args.port, auto=args.server_tz is None))
    except KeyboardInterrupt:
        pass
    finally:
        mt5.shutdown()
        EXEC.shutdown(wait=False)


if __name__ == "__main__":
    main()
