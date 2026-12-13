#!/usr/bin/env python3
"""Friday stock forecaster — four time-series models on hourly NSE prices.

Reads one JSON request on stdin and writes one JSON result on stdout (logs go
to stderr). The Go server (internal/stocks/forecast.go) calls it like this:

    {"symbol": "RELIANCE",
     "candles": [{"time": "2025-10-27T09:15:00+05:30", "close": 1450.2, "volume": 123}, ...],
     "future":  ["2026-10-26T09:15:00+05:30", ...],      # timestamps to predict
     "holdout": 35,                                      # bars used to score each model
     "season":  7}                                       # hourly bars per NSE session

Models (all work on log prices, so errors are proportional, like % moves):
  arimax  ARIMA(p,1,q) chosen by AIC, with calendar regressors
          (hour-of-session and weekday dummies — known in advance, so they are
          valid exogenous inputs for the future too).
  sarimax Seasonal ARIMA with a 7-bar (one trading day) season + weekday dummies.
  ets     Exponential smoothing (Holt-Winters / ETS): damped additive trend,
          additive 7-bar daily season.
  lstm    PyTorch LSTM on hourly log returns (+ hour/weekday features),
          5-day lookback, recursive multi-step forecast, MC-dropout bands.

Every model is first fitted WITHOUT the last `holdout` bars and scored on them
(MAE / RMSE / MAPE / direction hit-rate), then refitted on everything and used
for the real forecast. The ensemble weights models by 1/MAPE.

Run `python forecast.py --selftest` to try it on synthetic data.
"""
from __future__ import annotations

import json
import math
import sys
import time
import warnings
from datetime import datetime, timedelta, timezone

import numpy as np

warnings.filterwarnings("ignore")
ALPHA = 0.2  # 80% prediction interval


def log(*a):
    print(*a, file=sys.stderr, flush=True)


# ---------------------------------------------------------------- features
def calendar(times: list[datetime]) -> np.ndarray:
    """Hour-of-session (10:00..15:00 vs 09:00 base) and weekday (Tue..Fri vs Mon) dummies."""
    rows = []
    for t in times:
        h = [1.0 if t.hour == hh else 0.0 for hh in (10, 11, 12, 13, 14, 15)]
        d = [1.0 if t.weekday() == dd else 0.0 for dd in (1, 2, 3, 4)]
        rows.append(h + d)
    return np.asarray(rows, dtype=float)


def weekday_only(times: list[datetime]) -> np.ndarray:
    return np.asarray([[1.0 if t.weekday() == dd else 0.0 for dd in (1, 2, 3, 4)] for t in times], dtype=float)


def scores(pred: np.ndarray, actual: np.ndarray, last_close: float) -> dict:
    err = pred - actual
    prev_a = np.concatenate([[last_close], actual[:-1]])
    prev_p = np.concatenate([[last_close], pred[:-1]])
    hit = np.sign(actual - prev_a) == np.sign(pred - prev_p)
    return {
        "mae": float(np.mean(np.abs(err))),
        "rmse": float(math.sqrt(np.mean(err ** 2))),
        "mape": float(np.mean(np.abs(err) / actual) * 100),
        "direction": float(np.mean(hit) * 100),
    }


# ---------------------------------------------------------------- models
# Each fit_* takes (y_log, times, future_times) and returns (mean, lower, upper,
# spec) — all in log price, same length as future_times.

def fit_arimax(y, times, ftimes):
    from statsmodels.tsa.statespace.sarimax import SARIMAX
    warnings.simplefilter("ignore")  # statsmodels re-enables ConvergenceWarning on import

    X, Xf = calendar(times), calendar(ftimes)
    best = None
    for p in (0, 1, 2):
        for q in (0, 1, 2):
            try:
                m = SARIMAX(y, exog=X, order=(p, 1, q), trend="t",
                            enforce_stationarity=False, enforce_invertibility=False)
                r = m.fit(disp=False, maxiter=200)
                if best is None or r.aic < best[0].aic:
                    best = (r, (p, 1, q))
            except Exception as e:  # noqa: BLE001
                log("arimax", p, q, e)
    if best is None:
        raise RuntimeError("no ARIMA order converged")
    r, order = best
    f = r.get_forecast(len(ftimes), exog=Xf)
    ci = f.conf_int(alpha=ALPHA)
    return f.predicted_mean, ci[:, 0], ci[:, 1], f"ARIMA{order} + hour & weekday regressors"


def fit_sarimax(y, times, ftimes, season):
    from statsmodels.tsa.statespace.sarimax import SARIMAX
    warnings.simplefilter("ignore")  # statsmodels re-enables ConvergenceWarning on import

    X, Xf = weekday_only(times), weekday_only(ftimes)
    last_err = None
    for order, sorder in (((1, 1, 1), (1, 0, 1, season)), ((0, 1, 1), (1, 0, 1, season)), ((1, 1, 0), (1, 0, 0, season))):
        try:
            m = SARIMAX(y, exog=X, order=order, seasonal_order=sorder, trend="t",
                        enforce_stationarity=False, enforce_invertibility=False)
            r = m.fit(disp=False, maxiter=200)
            f = r.get_forecast(len(ftimes), exog=Xf)
            ci = f.conf_int(alpha=ALPHA)
            return f.predicted_mean, ci[:, 0], ci[:, 1], f"SARIMA{order}x{sorder} + weekday regressors"
        except Exception as e:  # noqa: BLE001
            last_err = e
            log("sarimax", order, sorder, e)
    raise RuntimeError(f"SARIMAX did not converge: {last_err}")


def fit_ets(y, times, ftimes, season):
    from statsmodels.tsa.exponential_smoothing.ets import ETSModel
    warnings.simplefilter("ignore")  # statsmodels re-enables ConvergenceWarning on import

    import pandas as pd

    m = ETSModel(pd.Series(y), error="add", trend="add", damped_trend=True, seasonal="add", seasonal_periods=season)
    r = m.fit(disp=False, maxiter=500)
    sf = r.get_prediction(start=len(y), end=len(y) + len(ftimes) - 1).summary_frame(alpha=ALPHA)
    return (sf["mean"].to_numpy(), sf["pi_lower"].to_numpy(), sf["pi_upper"].to_numpy(),
            f"ETS(A,Ad,A) — damped trend, {season}-bar daily season")


def fit_lstm(y, times, ftimes, lookback=35, epochs=40, samples=60):
    import torch
    from torch import nn

    torch.manual_seed(42)
    np.random.seed(42)
    torch.set_num_threads(max(1, min(4, torch.get_num_threads())))

    r = np.diff(y)                      # hourly log returns
    mu, sd = r.mean(), r.std() + 1e-9
    z = (r - mu) / sd

    def feats(ts):
        return np.asarray([[(t.hour - 9) / 6.0, t.weekday() / 4.0] for t in ts], dtype=np.float32)

    F = feats(times[1:])                # features aligned with returns
    X_all = np.column_stack([z, F]).astype(np.float32)
    xs, ys = [], []
    for i in range(lookback, len(z)):
        xs.append(X_all[i - lookback:i])
        ys.append(z[i])
    if len(xs) < 100:
        raise RuntimeError("not enough history for the LSTM")
    xs, ys = torch.tensor(np.stack(xs)), torch.tensor(np.asarray(ys, dtype=np.float32)).unsqueeze(1)
    n_val = max(50, len(xs) // 10)
    xtr, ytr, xva, yva = xs[:-n_val], ys[:-n_val], xs[-n_val:], ys[-n_val:]

    class Net(nn.Module):
        def __init__(self):
            super().__init__()
            self.lstm = nn.LSTM(3, 32, batch_first=True)
            self.drop = nn.Dropout(0.2)
            self.out = nn.Linear(32, 1)

        def forward(self, x):
            h, _ = self.lstm(x)
            return self.out(self.drop(h[:, -1]))

    net = Net()
    opt = torch.optim.Adam(net.parameters(), lr=3e-3)
    loss_fn = nn.MSELoss()
    best, best_state, patience = float("inf"), None, 0
    for ep in range(epochs):
        net.train()
        perm = torch.randperm(len(xtr))
        for b in range(0, len(xtr), 64):
            idx = perm[b:b + 64]
            opt.zero_grad()
            loss = loss_fn(net(xtr[idx]), ytr[idx])
            loss.backward()
            nn.utils.clip_grad_norm_(net.parameters(), 1.0)
            opt.step()
        net.eval()
        with torch.no_grad():
            v = loss_fn(net(xva), yva).item()
        if v < best - 1e-4:
            best, best_state, patience = v, {k: t.clone() for k, t in net.state_dict().items()}, 0
        else:
            patience += 1
            if patience >= 6:
                break
    if best_state:
        net.load_state_dict(best_state)

    # Recursive forecast; dropout left ON for Monte-Carlo uncertainty bands.
    ff = feats(ftimes)
    net.train()
    paths = np.zeros((samples, len(ftimes)))
    with torch.no_grad():
        for s in range(samples):
            win = X_all[-lookback:].copy()
            level = y[-1]
            for h in range(len(ftimes)):
                zhat = net(torch.tensor(win[None])).item()
                level += zhat * sd + mu
                paths[s, h] = level
                win = np.vstack([win[1:], np.asarray([[zhat, ff[h, 0], ff[h, 1]]], dtype=np.float32)])
    mean = paths.mean(axis=0)
    # MC dropout alone under-states risk; widen by the model's own residual noise.
    resid = float(math.sqrt(best)) * sd
    spread = np.sqrt(paths.var(axis=0) + (resid ** 2) * np.arange(1, len(ftimes) + 1))
    zq = 1.2816  # 80%
    return mean, mean - zq * spread, mean + zq * spread, f"LSTM(32) · {lookback}-bar lookback · {ep + 1} epochs"


MODELS = {
    "arimax": ("ARIMAX", lambda y, t, f, s: fit_arimax(y, t, f)),
    "sarimax": ("SARIMAX", lambda y, t, f, s: fit_sarimax(y, t, f, s)),
    "ets": ("Exponential smoothing", lambda y, t, f, s: fit_ets(y, t, f, s)),
    "lstm": ("LSTM", lambda y, t, f, s: fit_lstm(y, t, f)),
}


# ---------------------------------------------------------------- driver
def run(req: dict) -> dict:
    if not req.get("candles") or not req.get("future"):
        raise RuntimeError("request needs 'candles' and 'future'")
    candles = req["candles"]
    times = [datetime.fromisoformat(c["time"].replace("Z", "+00:00")) for c in candles]
    close = np.asarray([float(c["close"]) for c in candles])
    ftimes = [datetime.fromisoformat(t.replace("Z", "+00:00")) for t in req["future"]]
    H = int(req.get("holdout") or len(ftimes))
    season = int(req.get("season") or 7)
    wanted = req.get("models") or list(MODELS)
    if len(close) < 10 * season + H:
        raise RuntimeError(f"need more history (got {len(close)} hourly bars)")

    y = np.log(close)
    ytr, ttr, tte, ate = y[:-H], times[:-H], times[-H:], close[-H:]
    last_train = float(close[-H - 1])

    out = {"symbol": req.get("symbol"), "bars": len(close), "season": season, "holdout": H,
           "interval": "80%", "trained_from": times[0].isoformat(), "trained_to": times[-1].isoformat(),
           "last_close": float(close[-1]),
           "backtest": {"times": [t.isoformat() for t in tte], "actual": ate.round(2).tolist(),
                        "naive_mape": scores(np.full(H, last_train), ate, last_train)["mape"]},
           "models": []}

    for mid in wanted:
        name, fn = MODELS[mid]
        m = {"id": mid, "name": name}
        t0 = time.time()
        try:
            bt_mean, _, _, _ = fn(ytr, ttr, tte, season)
            bt = np.exp(np.asarray(bt_mean))
            m["backtest"] = scores(bt, ate, last_train)
            m["backtest_pred"] = bt.round(2).tolist()
            mean, lo, hi, spec = fn(y, times, ftimes, season)
            m["spec"] = spec
            m["predictions"] = [
                {"time": t.isoformat(), "value": round(float(math.exp(a)), 2),
                 "lower": round(float(math.exp(b)), 2), "upper": round(float(math.exp(c)), 2)}
                for t, a, b, c in zip(ftimes, np.asarray(mean), np.asarray(lo), np.asarray(hi))
            ]
        except Exception as e:  # noqa: BLE001
            log(mid, "failed:", repr(e))
            m["error"] = str(e)[:300] or e.__class__.__name__
        m["seconds"] = round(time.time() - t0, 1)
        log(f"{mid}: {m['seconds']}s", m.get("backtest", m.get("error")))
        out["models"].append(m)

    ok = [m for m in out["models"] if "predictions" in m]
    if len(ok) >= 2:
        w = np.asarray([1 / max(m["backtest"]["mape"], 1e-6) for m in ok])
        w = w / w.sum()
        def blend(key, i):
            return float(sum(wi * m["predictions"][i][key] for wi, m in zip(w, ok)))
        bt = sum(wi * np.asarray(m["backtest_pred"]) for wi, m in zip(w, ok))
        out["models"].append({
            "id": "ensemble", "name": "Ensemble",
            "spec": "Weighted by 1 / back-test MAPE: " + ", ".join(f"{m['name']} {wi:.0%}" for m, wi in zip(ok, w)),
            "backtest": scores(bt, ate, last_train), "backtest_pred": np.round(bt, 2).tolist(),
            "predictions": [{"time": ftimes[i].isoformat(), "value": round(blend("value", i), 2),
                             "lower": round(blend("lower", i), 2), "upper": round(blend("upper", i), 2)}
                            for i in range(len(ftimes))],
            "seconds": 0,
        })
    if not ok:
        raise RuntimeError("; ".join(f"{m['name']}: {m.get('error')}" for m in out["models"]))
    return out


def selftest():
    ist = timezone(timedelta(hours=5, minutes=30))
    rng = np.random.default_rng(1)
    times, t = [], datetime(2025, 10, 27, tzinfo=ist)
    while len(times) < 1750:
        if t.weekday() < 5:
            times += [t.replace(hour=h, minute=15) for h in range(9, 16)]
        t += timedelta(days=1)
    n = len(times)
    season = np.tile([0.002, 0.001, 0, -0.001, 0, 0.001, 0.002], n // 7 + 1)[:n]
    price = 1400 * np.exp(np.cumsum(rng.normal(0.0002, 0.004, n)) + season)
    fut, d = [], times[-1] + timedelta(days=1)
    while len(fut) < 35:
        if d.weekday() < 5:
            fut += [d.replace(hour=h, minute=15) for h in range(9, 16)]
        d += timedelta(days=1)
    req = {"symbol": "TEST", "candles": [{"time": a.isoformat(), "close": float(p)} for a, p in zip(times, price)],
           "future": [f.isoformat() for f in fut], "holdout": 35, "season": 7}
    return run(req)


def main():
    try:
        res = selftest() if "--selftest" in sys.argv else run(json.load(sys.stdin))
        json.dump(res, sys.stdout)
    except Exception as e:  # noqa: BLE001
        json.dump({"error": str(e)}, sys.stdout)
        sys.exit(1)


if __name__ == "__main__":
    main()
