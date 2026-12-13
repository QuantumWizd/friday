#!/usr/bin/env python3
"""HTTP wrapper around forecast.py so the forecaster can run as its own
service (Docker locally, a separate Railway service in production).

    POST /forecast   body = forecast.py request JSON  ->  forecast.py result JSON
    GET  /health     -> {"ok": true, "torch": "...", "statsmodels": "..."}

Listens on $PORT (Railway sets it; default 7090) on all IPv4 + IPv6
addresses, so Railway's private network (forecaster.railway.internal) works.
Only a couple of forecasts run at once — each one keeps a CPU busy.
"""
from __future__ import annotations

import json
import os
import socket
import threading
import time
import traceback
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import forecast

MAX_BODY = 20 << 20
SLOTS = threading.BoundedSemaphore(int(os.environ.get("FORECAST_CONCURRENCY", "2")))


def versions() -> dict:
    out = {}
    for mod in ("numpy", "pandas", "statsmodels", "torch"):
        try:
            out[mod] = __import__(mod).__version__
        except Exception as e:  # noqa: BLE001
            out[mod] = f"missing ({e.__class__.__name__})"
    return out


class Handler(BaseHTTPRequestHandler):
    server_version = "friday-forecaster/1"

    def _send(self, code: int, obj: dict):
        body = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path.rstrip("/") in ("/health", ""):
            return self._send(200, {"ok": True, **versions()})
        self._send(404, {"error": "not found"})

    def do_POST(self):
        if self.path.rstrip("/") != "/forecast":
            return self._send(404, {"error": "not found"})
        n = int(self.headers.get("Content-Length") or 0)
        if n <= 0 or n > MAX_BODY:
            return self._send(400, {"error": "missing or too large body"})
        try:
            req = json.loads(self.rfile.read(n))
        except Exception:  # noqa: BLE001
            return self._send(400, {"error": "invalid JSON"})
        if not SLOTS.acquire(timeout=300):
            return self._send(503, {"error": "forecaster busy — try again in a minute"})
        t0 = time.time()
        try:
            res = forecast.run(req)
            forecast.log(f"{req.get('symbol')}: done in {time.time() - t0:.1f}s")
            self._send(200, res)
        except Exception as e:  # noqa: BLE001
            forecast.log(traceback.format_exc())
            self._send(422, {"error": str(e) or e.__class__.__name__})
        finally:
            SLOTS.release()

    def log_message(self, fmt, *args):  # quieter access log on stderr
        forecast.log("%s %s" % (self.address_string(), fmt % args))


class DualStackServer(ThreadingHTTPServer):
    address_family = socket.AF_INET6
    daemon_threads = True

    def server_bind(self):
        try:
            self.socket.setsockopt(socket.IPPROTO_IPV6, socket.IPV6_V6ONLY, 0)
        except OSError:
            pass
        super().server_bind()


def main():
    port = int(os.environ.get("PORT", "7090"))
    try:
        srv = DualStackServer(("::", port), Handler)
    except OSError:  # no IPv6 in this environment
        srv = ThreadingHTTPServer(("0.0.0.0", port), Handler)
    forecast.log(f"friday forecaster listening on :{port}", versions())
    srv.serve_forever()


if __name__ == "__main__":
    main()
