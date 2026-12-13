// Excel export of a forecast. exceljs is loaded only when the button is used.
import type { ForecastDoc } from './forecast.svelte';
import { workingModels } from './forecast.svelte';

const IST = 'Asia/Kolkata';
const fmtTime = (iso: string) =>
  new Date(iso).toLocaleString('en-GB', { timeZone: IST, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false });

export async function exportForecastXlsx(doc: ForecastDoc) {
  const { default: ExcelJS } = await import('exceljs');
  const f = doc.forecast;
  const r = f.result;
  const models = workingModels(r);
  const actual = new Map(doc.actuals.map((a) => [new Date(a.time).getTime(), a.close]));

  const wb = new ExcelJS.Workbook();
  wb.creator = 'Friday';
  wb.created = new Date();

  const head = (ws: any, row: number) => {
    const rr = ws.getRow(row);
    rr.font = { bold: true, color: { argb: 'FFFFFFFF' } };
    rr.fill = { type: 'pattern', pattern: 'solid', fgColor: { argb: 'FF1C1C1F' } };
  };
  const money = '#,##0.00';

  // ── Summary ──
  const s = wb.addWorksheet('Summary');
  s.columns = [{ width: 26 }, { width: 50 }, { width: 14 }, { width: 14 }, { width: 14 }, { width: 16 }, { width: 12 }];
  s.addRow([`${f.symbol} — hourly forecast, next ${new Set(models[0]?.predictions?.map((p) => p.time.slice(0, 10))).size} trading days`]).font = { bold: true, size: 14 };
  s.addRow(['Company', f.name || f.symbol]);
  s.addRow(['Generated (IST)', fmtTime(f.created_at)]);
  s.addRow(['Trained on', `${r.bars} hourly bars, ${fmtTime(r.trained_from)} → ${fmtTime(r.trained_to)}`]);
  s.addRow(['Last close', r.last_close]).getCell(2).numFmt = money;
  s.addRow(['Forecast window (IST)', `${fmtTime(f.horizon_from)} → ${fmtTime(f.horizon_to)}`]);
  s.addRow(['Prediction band', `${r.interval} interval (lower / upper)`]);
  s.addRow(['Best model (back-test)', models.find((m) => m.id === f.best_model)?.name ?? f.best_model]);
  s.addRow(['Naive "no change" error', `${r.backtest.naive_mape.toFixed(2)}% MAPE — a model should beat this`]);
  s.addRow([]);
  s.addRow(['Model', 'Specification', 'MAPE %', 'MAE ₹', 'RMSE ₹', 'Direction hit %', 'Train sec']);
  head(s, s.rowCount);
  for (const m of r.models) {
    const b = m.backtest;
    const row = s.addRow([m.name, m.error ? 'FAILED: ' + m.error : m.spec ?? '', b?.mape, b?.mae, b?.rmse, b?.direction, m.seconds]);
    [3, 4, 5, 6].forEach((c) => (row.getCell(c).numFmt = '0.00'));
  }
  s.addRow([]);
  s.addRow(['How to read', `Each model was first trained without the last ${r.holdout} hours and scored on them (MAPE = average % miss). Then it was retrained on everything to predict the hours ahead. Not investment advice.`]);
  s.getCell(`B${s.rowCount}`).alignment = { wrapText: true };

  // ── Forecast (one row per future hour) ──
  const w = wb.addWorksheet('Hourly forecast');
  const cols: string[] = ['Time (IST)'];
  for (const m of models) cols.push(m.name, `${m.name} low`, `${m.name} high`);
  const hasActual = doc.actuals.length > 0;
  if (hasActual) cols.push('Actual');
  w.addRow(cols);
  head(w, 1);
  w.columns = cols.map((c, i) => ({ width: i === 0 ? 20 : c.endsWith('low') || c.endsWith('high') ? 13 : 16 }));
  const times = models[0]?.predictions?.map((p) => p.time) ?? [];
  times.forEach((t, i) => {
    const row: (string | number | null)[] = [fmtTime(t)];
    for (const m of models) {
      const p = m.predictions![i];
      row.push(p.value, p.lower, p.upper);
    }
    if (hasActual) row.push(actual.get(new Date(t).getTime()) ?? null);
    const rr = w.addRow(row);
    for (let c = 2; c <= row.length; c++) rr.getCell(c).numFmt = money;
  });
  w.views = [{ state: 'frozen', xSplit: 1, ySplit: 1 }];

  // ── One sheet per model ──
  for (const m of models) {
    const ws = wb.addWorksheet(m.name.slice(0, 31));
    ws.addRow([m.name, m.spec ?? '']).font = { bold: true };
    ws.addRow([]);
    ws.addRow(['Time (IST)', 'Predicted', 'Low', 'High', 'Change vs last close %', ...(hasActual ? ['Actual', 'Error %'] : [])]);
    head(ws, 3);
    ws.columns = [{ width: 20 }, { width: 14 }, { width: 14 }, { width: 14 }, { width: 22 }, { width: 14 }, { width: 12 }];
    for (const p of m.predictions!) {
      const a = actual.get(new Date(p.time).getTime());
      const rr = ws.addRow([fmtTime(p.time), p.value, p.lower, p.upper, ((p.value / r.last_close - 1) * 100),
        ...(hasActual ? [a ?? null, a ? ((p.value - a) / a) * 100 : null] : [])]);
      [2, 3, 4, 6].forEach((c) => (rr.getCell(c).numFmt = money));
      [5, 7].forEach((c) => (rr.getCell(c).numFmt = '0.00'));
    }
  }

  // ── Back-test: how each model did on the held-out hours ──
  const bt = wb.addWorksheet('Back-test');
  const btModels = r.models.filter((m) => m.backtest_pred?.length);
  bt.addRow(['Time (IST)', 'Actual', ...btModels.map((m) => m.name)]);
  head(bt, 1);
  bt.columns = [{ width: 20 }, ...Array(btModels.length + 1).fill({ width: 16 })];
  r.backtest.times.forEach((t, i) => {
    const rr = bt.addRow([fmtTime(t), r.backtest.actual[i], ...btModels.map((m) => m.backtest_pred![i])]);
    for (let c = 2; c <= btModels.length + 2; c++) rr.getCell(c).numFmt = money;
  });

  // ── Recent hourly prices the forecast started from ──
  const hist = wb.addWorksheet('Recent prices');
  hist.addRow(['Time (IST)', 'Open', 'High', 'Low', 'Close', 'Volume']);
  head(hist, 1);
  hist.columns = [{ width: 20 }, { width: 12 }, { width: 12 }, { width: 12 }, { width: 12 }, { width: 14 }];
  for (const c of doc.context) {
    const rr = hist.addRow([fmtTime(c.time), c.open, c.high, c.low, c.close, c.volume]);
    [2, 3, 4, 5].forEach((i) => (rr.getCell(i).numFmt = money));
  }

  const buf = await wb.xlsx.writeBuffer();
  const blob = new Blob([buf], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' });
  const a = document.createElement('a');
  const stamp = new Date(f.created_at).toISOString().slice(0, 16).replace(/[:T]/g, '-');
  a.href = URL.createObjectURL(blob);
  a.download = `${f.symbol}-hourly-forecast-${stamp}.xlsx`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 4000);
}
