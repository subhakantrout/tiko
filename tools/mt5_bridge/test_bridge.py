"""Offline test of mt5_bridge.py against a fake MetaTrader5 module (runs on any OS):

    pip install aiohttp numpy tzdata
    python test_bridge.py
"""
import asyncio
import contextlib
import os
import re
import sys
import tempfile
import time
import types
import unittest
from datetime import datetime, timezone

import numpy as np

# --- a fake terminal ----------------------------------------------------

SECONDS = {"M1": 60, "M5": 300, "H1": 3600, "D1": 86400}
DTYPE = [("time", "<i8"), ("open", "<f8"), ("high", "<f8"), ("low", "<f8"), ("close", "<f8"),
         ("tick_volume", "<u8"), ("spread", "<i4"), ("real_volume", "<u8")]


class Fake(types.ModuleType):
    def __init__(self):
        super().__init__("MetaTrader5")
        for i, n in enumerate(["M1", "M2", "M3", "M4", "M5", "M6", "M10", "M12", "M15", "M20", "M30",
                               "H1", "H2", "H3", "H4", "H6", "H8", "H12", "D1", "W1", "MN1"]):
            setattr(self, "TIMEFRAME_" + n, n)  # the timeframe is its own name here
        self.server_now = 0  # the terminal's clock, server time as epoch seconds
        self.bid = 1.1
        self.watch = {"EURUSD": True, "XAUUSD": False}
        self.rate_calls = []
        self.running = True

    def initialize(self, *a, **k):
        return True

    def shutdown(self):
        pass

    def last_error(self):
        return (1, "fake")

    def terminal_info(self):
        return types.SimpleNamespace(company="Fake Broker") if self.running else None

    def _info(self, name):
        return types.SimpleNamespace(name=name, description=name + " desc", path="Forex\\" + name, digits=5,
                                     point=0.00001, trade_tick_size=0.00001, currency_profit="USD",
                                     visible=self.watch[name])

    def symbols_get(self):
        return tuple(self._info(n) for n in self.watch)

    def symbol_info(self, name):
        return self._info(name) if name in self.watch else None

    def symbol_select(self, name, on):
        self.watch[name] = on
        return True

    def symbol_info_tick(self, name):
        if name not in self.watch:
            return None
        return types.SimpleNamespace(time=int(self.server_now), time_msc=int(self.server_now * 1000), bid=self.bid, ask=self.bid + 0.0001, last=0.0)

    def _rates(self, tf, end, count):
        p = SECONDS[tf]
        last_open = end // p * p
        rows = []
        for i in range(count - 1, -1, -1):
            t = last_open - i * p
            base = 1.0 + (t // p % 1000) * 0.0001
            c = self.bid if t == self.server_now // p * p else base + 0.00005
            rows.append((t, base, max(base, c) + 0.0001, min(base, c) - 0.0001, c, 10 + i, 1, 0))
        return np.array(rows, dtype=DTYPE)

    def copy_rates_from_pos(self, name, tf, pos, count):
        self.rate_calls.append(("pos", name, tf, count))
        return self._rates(tf, int(self.server_now), count)

    def copy_rates_from(self, name, tf, when, count):
        self.rate_calls.append(("from", name, tf, count, int(when.timestamp())))
        return self._rates(tf, int(when.timestamp()), count)


FAKE = Fake()
sys.modules["MetaTrader5"] = FAKE

import mt5_bridge  # noqa: E402  (needs the fake first)
from aiohttp import WSMsgType  # noqa: E402
from aiohttp.test_utils import TestClient, TestServer  # noqa: E402


def epoch(*ymdhm):
    return int(datetime(*ymdhm, tzinfo=timezone.utc).timestamp())


@contextlib.asynccontextmanager
async def trading(offset):
    """Prices ticking on a broker whose server time is offset seconds from UTC."""
    async def tick():
        while True:
            FAKE.server_now = time.time() + offset
            await asyncio.sleep(0.02)

    task = asyncio.create_task(tick())
    try:
        yield
    finally:
        task.cancel()


class BridgeTest(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        mt5_bridge.CLOCK = mt5_bridge.Clock("ny")
        FAKE.server_now = epoch(2026, 7, 1, 15, 3)  # 12:03 UTC; the broker is on UTC+3 in US summer
        FAKE.bid = 1.2345
        FAKE.watch = {"EURUSD": True, "XAUUSD": False}
        FAKE.running = True
        self.client = TestClient(TestServer(mt5_bridge.make_app()))
        await self.client.start_server()

    async def asyncTearDown(self):
        await self.client.close()

    async def test_candles_are_in_utc_summer_and_winter(self):
        r = await self.client.get("/candles", params={"symbol": "EURUSD", "tf": "M5", "count": 3})
        bars = (await r.json())["candles"]
        self.assertEqual(len(bars), 3)
        self.assertEqual(bars[-1]["t"], epoch(2026, 7, 1, 12, 0) * 1000)  # server 15:00 is 12:00 UTC
        self.assertEqual(bars[-1]["t"] - bars[-2]["t"], 300_000)
        FAKE.server_now = epoch(2026, 12, 1, 14, 3)  # UTC+2 in winter
        r = await self.client.get("/candles", params={"symbol": "EURUSD", "tf": "M5", "count": 1})
        self.assertEqual((await r.json())["candles"][-1]["t"], epoch(2026, 12, 1, 12, 0) * 1000)

    async def test_candles_before_a_time(self):
        to = epoch(2026, 7, 1, 10, 0) * 1000
        r = await self.client.get("/candles", params={"symbol": "EURUSD", "tf": "H1", "count": 2, "to": to})
        bars = (await r.json())["candles"]
        self.assertEqual(bars[-1]["t"], to)  # at or before `to`
        self.assertEqual(FAKE.rate_calls[-1][4], epoch(2026, 7, 1, 13, 0))  # asked in server time

    async def test_symbols_and_unknown_symbol(self):
        r = await self.client.get("/symbols")
        got = (await r.json())["symbols"]
        self.assertEqual({s["name"] for s in got}, {"EURUSD", "XAUUSD"})  # hidden ones too
        self.assertEqual(got[0]["tick_size"], 0.00001)
        r = await self.client.get("/candles", params={"symbol": "NOPE", "tf": "M5"})
        self.assertEqual(r.status, 404)
        self.assertIn("unknown symbol", (await r.json())["error"])
        r = await self.client.get("/candles", params={"symbol": "EURUSD", "tf": "M7"})
        self.assertEqual(r.status, 400)

    async def test_candles_add_a_symbol_to_market_watch(self):
        r = await self.client.get("/candles", params={"symbol": "XAUUSD", "tf": "M5", "count": 1})
        self.assertEqual(r.status, 200)
        self.assertTrue(FAKE.watch["XAUUSD"])

    async def test_web_pages_are_refused(self):
        for name, headers in {
            "another site's request": {"Origin": "https://evil.example"},
            "another site's image or script": {"Sec-Fetch-Site": "cross-site"},
            "a site whose name was pointed at this computer": {"Host": "evil.example:8765"},
        }.items():
            with self.subTest(name):
                r = await self.client.get("/candles", params={"symbol": "XAUUSD", "tf": "M5"}, headers=headers)
                self.assertEqual(r.status, 403)
                self.assertFalse(FAKE.watch["XAUUSD"])  # nor does it change the terminal's Market Watch
        r = await self.client.get("/symbols", headers={"Host": "localhost:8765"})
        self.assertEqual(r.status, 200)

    async def test_status_endpoint(self):
        r = await self.client.get("/status")
        self.assertEqual(r.status, 200)
        d = await r.json()
        self.assertTrue(d["ok"])
        self.assertIn("server_tz", d)
        self.assertIn("connected", d)

    def test_only_reads(self):
        with open(mt5_bridge.__file__, encoding="utf-8") as f:
            used = set(re.findall(r"\bmt5\.(\w+)", f.read()))
        self.assertLessEqual(used, {
            "initialize", "shutdown", "last_error", "terminal_info", "symbols_get", "symbol_info", "symbol_info_tick",
            "symbol_select", "copy_rates_from", "copy_rates_from_pos",
            "copy_ticks_from", "copy_ticks_range",
            "market_book_add", "market_book_get", "market_book_release"})

    async def test_bars_stream_forming_then_closed(self):
        ws = await self.client.ws_connect("/ws/bars", params={"symbol": "EURUSD", "tf": "M5"})
        first = await asyncio.wait_for(ws.receive_json(), 3)
        self.assertFalse(first["closed"])
        self.assertEqual(first["t"], epoch(2026, 7, 1, 12, 0) * 1000)
        FAKE.bid = 1.3
        moved = await asyncio.wait_for(ws.receive_json(), 3)
        self.assertEqual((moved["t"], moved["c"], moved["closed"]), (first["t"], 1.3, False))
        FAKE.server_now = epoch(2026, 7, 1, 15, 5)  # the next bar opens
        closed = await asyncio.wait_for(ws.receive_json(), 3)
        self.assertTrue(closed["closed"])
        self.assertEqual(closed["t"], first["t"])
        fresh = await asyncio.wait_for(ws.receive_json(), 3)
        self.assertFalse(fresh["closed"])
        self.assertEqual(fresh["t"], epoch(2026, 7, 1, 12, 5) * 1000)
        await ws.close()

    async def test_bars_stream_ends_when_it_missed_bars(self):
        ws = await self.client.ws_connect("/ws/bars", params={"symbol": "EURUSD", "tf": "M5"})
        await asyncio.wait_for(ws.receive_json(), 3)
        FAKE.server_now += 25 * 60  # the computer slept: Tiko connects again and asks for the bars between
        m = await asyncio.wait_for(ws.receive(), 3)
        self.assertEqual(m.type, WSMsgType.CLOSE)

    async def test_streams_end_when_the_server_time_is_corrected(self):
        ws = await self.client.ws_connect("/ws/bars", params={"symbol": "EURUSD", "tf": "M5"})
        await asyncio.wait_for(ws.receive_json(), 3)
        mt5_bridge.CLOCK = mt5_bridge.Clock("fixed", 0)
        m = await asyncio.wait_for(ws.receive(), 3)
        self.assertEqual(m.type, WSMsgType.CLOSE)

    async def test_notices_the_terminal_closing(self):
        gone = asyncio.create_task(mt5_bridge.terminal_closed(every=0.01))
        await asyncio.sleep(0.1)
        self.assertFalse(gone.done())
        FAKE.running = False
        await asyncio.wait_for(gone, 3)

    async def test_quotes_stream_sends_changes_only(self):
        ws = await self.client.ws_connect("/ws/quotes", params={"symbols": "EURUSD,XAUUSD"})
        got = {}
        for _ in range(2):
            m = await asyncio.wait_for(ws.receive_json(), 3)
            got[m["s"]] = m
        self.assertEqual(got["EURUSD"]["p"], 1.2345)
        self.assertEqual(got["EURUSD"]["t"], epoch(2026, 7, 1, 12, 3) * 1000)
        self.assertGreater(got["EURUSD"]["o"], 0)
        with self.assertRaises(asyncio.TimeoutError):  # nothing moved: nothing sent
            await asyncio.wait_for(ws.receive_json(), 0.5)
        FAKE.bid = 1.2350
        m = await asyncio.wait_for(ws.receive_json(), 3)
        self.assertEqual(m["p"], 1.2350)
        await ws.close()

    async def test_clock_reads_the_server_offset_off_live_ticks(self):
        ny = mt5_bridge.CLOCKS["ny"].offset(time.time())
        for offset in (0, ny, 5.5 * 3600):
            async with trading(offset):
                self.assertEqual(await mt5_bridge.measure_offset(timeout=3, settle=0.2), offset)

    async def test_clock_says_nothing_while_markets_are_shut(self):
        ny = mt5_bridge.CLOCKS["ny"].offset(time.time())
        for minutes in (10, 30, 60, 600, 2880):  # since the last tick
            with self.subTest(minutes=minutes):
                FAKE.server_now = time.time() + ny - minutes * 60
                self.assertIsNone(await mt5_bridge.measure_offset(timeout=0.3, settle=0.1))

    async def test_clock_is_not_fooled_by_old_ticks_loading(self):
        FAKE.server_now = time.time() - 8 * 3600
        task = asyncio.create_task(mt5_bridge.measure_offset(timeout=0.8, settle=0.1))
        for _ in range(4):  # the last prices before the close, coming in as the terminal connects
            await asyncio.sleep(0.15)
            FAKE.server_now += 40
        self.assertIsNone(await task)

    def test_clock_picked_shows_the_offset_all_year(self):
        summer, winter = epoch(2026, 7, 1, 12), epoch(2026, 12, 1, 12)
        between = epoch(2026, 3, 20, 12)  # the US is on summer time, Europe not yet
        pick = mt5_bridge.pick_clock
        ny, eu = pick(3 * 3600, None, between), pick(2 * 3600, None, between)
        self.assertEqual([ny.offset(t) for t in (winter, between, summer)], [7200, 10800, 10800])
        self.assertEqual([eu.offset(t) for t in (winter, between, summer)], [7200, 7200, 10800])
        self.assertEqual(pick(3 * 3600, eu, summer), eu)  # one that still fits is kept
        three = pick(3 * 3600, None, winter)
        self.assertEqual([three.offset(t) for t in (winter, summer)], [10800, 10800])

    def test_day_and_week_open_at_the_servers_midnight(self):
        ny = mt5_bridge.CLOCKS["ny"]
        for server, utc in {
            (2026, 7, 1): (2026, 6, 30, 21),  # 17:00 in New York
            (2026, 12, 1): (2026, 11, 30, 22),
            (2026, 3, 8): (2026, 3, 7, 22),  # the week the US clocks go forward
            (2026, 3, 9): (2026, 3, 8, 21),
            (2026, 11, 1): (2026, 10, 31, 21),  # and back
            (2026, 11, 2): (2026, 11, 1, 22),
        }.items():
            self.assertEqual(ny.to_utc(epoch(*server)), epoch(*utc))
            self.assertEqual(ny.to_server(epoch(*utc)), epoch(*server))

    def test_clock_is_remembered(self):
        with tempfile.TemporaryDirectory() as d:
            mt5_bridge.STATE_FILE = os.path.join(d, "state.json")
            self.assertIsNone(mt5_bridge.load_state())
            for clock in (mt5_bridge.CLOCKS["eu"], mt5_bridge.Clock("fixed", 5.5 * 3600)):
                mt5_bridge.save_state(clock)
                self.assertEqual(mt5_bridge.load_state(), clock)

    def test_classify_ticks_exchange_and_proxy(self):
        old_clock = mt5_bridge.CLOCK
        mt5_bridge.CLOCK = mt5_bridge.Clock("fixed", 0)
        try:
            # Retail CFD ticks: bid/ask only -> uptick/downtick proxy.
            cfd_rows = [
                types.SimpleNamespace(time=1000, time_msc=1000100, bid=2650.0, ask=2650.2, last=0.0, volume=0, volume_real=0.0, flags=0),
                types.SimpleNamespace(time=1000, time_msc=1000200, bid=2650.5, ask=2650.7, last=0.0, volume=0, volume_real=0.0, flags=0),
                types.SimpleNamespace(time=1000, time_msc=1000200, bid=2650.1, ask=2650.3, last=0.0, volume=0, volume_real=0.0, flags=0),
            ]
            parsed, mode, _, _ = mt5_bridge.classify_ticks(cfd_rows)
            self.assertEqual(mode, "proxy")
            self.assertEqual(len(parsed), 3)
            self.assertTrue(parsed[1]["b"])
            self.assertFalse(parsed[2]["b"])
            self.assertLess(parsed[1]["id"], parsed[2]["id"])

            # Exchange ticks: real last + volume + TICK_FLAG_BUY/SELL.
            ex_rows = [
                types.SimpleNamespace(time=1000, time_msc=1000100, bid=100.0, ask=100.5, last=100.5, volume=5, volume_real=5.5, flags=mt5_bridge.TICK_FLAG_BUY),
                types.SimpleNamespace(time=1000, time_msc=1000200, bid=100.0, ask=100.5, last=100.0, volume=2, volume_real=0.0, flags=mt5_bridge.TICK_FLAG_SELL),
            ]
            parsed_ex, mode_ex, _, _ = mt5_bridge.classify_ticks(ex_rows)
            self.assertEqual(mode_ex, "exchange")
            self.assertEqual((parsed_ex[0]["p"], parsed_ex[0]["q"], parsed_ex[0]["b"]), (100.5, 5.5, True))
            self.assertEqual((parsed_ex[1]["p"], parsed_ex[1]["q"], parsed_ex[1]["b"]), (100.0, 2.0, False))

            # Lee-Ready quote rule: last price without buy/sell flags.
            lr_rows = [
                types.SimpleNamespace(time=1000, time_msc=1000100, bid=100.0, ask=100.4, last=100.4, volume=3, volume_real=3.0, flags=0),  # at ask -> buy
                types.SimpleNamespace(time=1000, time_msc=1000200, bid=100.0, ask=100.4, last=100.0, volume=4, volume_real=4.0, flags=0),  # at bid -> sell
                types.SimpleNamespace(time=1000, time_msc=1000300, bid=100.0, ask=100.4, last=100.3, volume=1, volume_real=1.0, flags=0),  # > mid -> buy
                types.SimpleNamespace(time=1000, time_msc=1000400, bid=100.0, ask=100.4, last=100.1, volume=1, volume_real=1.0, flags=0),  # < mid -> sell
            ]
            parsed_lr, mode_lr, _, _ = mt5_bridge.classify_ticks(lr_rows)
            self.assertEqual(mode_lr, "exchange")
            self.assertEqual([t["b"] for t in parsed_lr], [True, False, True, False])

            # OTC spread-twitch filter: symmetric bid/ask widening with zero volume is dropped.
            spread_rows = [
                types.SimpleNamespace(time=1000, time_msc=1000100, bid=2650.0, ask=2650.2, last=0.0, volume=0, volume_real=0.0, flags=0),
                types.SimpleNamespace(time=1000, time_msc=1000200, bid=2649.9, ask=2650.3, last=0.0, volume=0, volume_real=0.0, flags=0),  # pure widen, same mid 2650.1
                types.SimpleNamespace(time=1000, time_msc=1000300, bid=2650.2, ask=2650.4, last=0.0, volume=0, volume_real=0.0, flags=0),  # mid rises -> buy
            ]
            parsed_sp, mode_sp, _, _ = mt5_bridge.classify_ticks(spread_rows)
            self.assertEqual(mode_sp, "proxy")
            self.assertEqual(len(parsed_sp), 2)
            self.assertTrue(parsed_sp[1]["b"])
        finally:
            mt5_bridge.CLOCK = old_clock

    async def test_ticks_and_book_endpoints(self):
        old_clock = mt5_bridge.CLOCK
        mt5_bridge.CLOCK = mt5_bridge.Clock("fixed", 0)
        FAKE.copy_ticks_range = lambda name, start, end, flags: [
            types.SimpleNamespace(time=100, time_msc=100100, bid=2650.0, ask=2650.2, last=0.0, volume=0, volume_real=0.0, flags=0),
            types.SimpleNamespace(time=100, time_msc=100200, bid=2650.3, ask=2650.5, last=0.0, volume=0, volume_real=0.0, flags=0),
        ]
        FAKE.copy_ticks_from = lambda name, start, count, flags: FAKE.copy_ticks_range(name, start, start, flags)
        FAKE.market_book_add = lambda name: True
        FAKE.market_book_release = lambda name: True
        FAKE.market_book_get = lambda name: [
            types.SimpleNamespace(type=mt5_bridge.BOOK_TYPE_SELL, price=2651.0, volume=10, volume_dbl=10.5),
            types.SimpleNamespace(type=mt5_bridge.BOOK_TYPE_BUY, price=2650.0, volume=8, volume_dbl=8.0),
        ]
        try:
            r = await self.client.get("/ticks?symbol=EURUSD&from=100000&to=101000&count=10")
            self.assertEqual(r.status, 200)
            data = await r.json()
            self.assertEqual(data["mode"], "proxy")
            self.assertEqual(len(data["ticks"]), 2)

            rb = await self.client.get("/book?symbol=EURUSD")
            self.assertEqual(rb.status, 200)
            bd = await rb.json()
            self.assertFalse(bd["empty"])
            self.assertEqual(bd["bids"], [[2650.0, 8.0]])
            self.assertEqual(bd["asks"], [[2651.0, 10.5]])

            FAKE.market_book_get = lambda name: ()
            rb2 = await self.client.get("/book?symbol=EURUSD")
            bd2 = await rb2.json()
            self.assertTrue(bd2["empty"])

            # Mixed ticks must not stickily label proxy ticks as "exchange", and
            # spread fields are emitted when bid/ask are valid.
            mixed = [
                types.SimpleNamespace(time=1000, time_msc=1000100, bid=100.0, ask=100.5, last=100.5, volume=5, volume_real=5.0, flags=mt5_bridge.TICK_FLAG_BUY),
                types.SimpleNamespace(time=1000, time_msc=1000100, bid=100.2, ask=100.6, last=0.0, volume=0, volume_real=0.0, flags=0),
            ]
            mp, mmode, _, _ = mt5_bridge.classify_ticks(mixed)
            self.assertEqual(mmode, "exchange")
            self.assertEqual(mp[0]["m"], "exchange")
            self.assertEqual(mp[1]["m"], "proxy")
            self.assertAlmostEqual(mp[1]["sp"], 0.4)

            # Book refcount: overlapping acquire/release only releases MT5 book at zero.
            releases = []
            adds = []
            FAKE.market_book_add = lambda name: (adds.append(name), True)[1]
            FAKE.market_book_release = lambda name: releases.append(name)
            mt5_bridge.BOOK_REFS.clear()
            self.assertTrue(mt5_bridge.book_acquire("EURUSD"))
            self.assertTrue(mt5_bridge.book_acquire("EURUSD"))
            mt5_bridge.book_release("EURUSD")
            self.assertEqual(releases, [])
            mt5_bridge.book_release("EURUSD")
            self.assertEqual(adds, ["EURUSD"])
            self.assertEqual(releases, ["EURUSD"])
        finally:
            mt5_bridge.BOOK_REFS.clear()
            mt5_bridge.CLOCK = old_clock
            for attr in ("copy_ticks_range", "copy_ticks_from", "market_book_add", "market_book_release", "market_book_get"):
                if hasattr(FAKE, attr):
                    delattr(FAKE, attr)


if __name__ == "__main__":
    unittest.main()
