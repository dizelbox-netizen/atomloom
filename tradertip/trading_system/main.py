"""Точка входа ИИ2: walk-forward валидация + прогноз в predictions.json для движка Go.

CLI:
  python main.py --dir ../ai_strategy_data/ai2/csv            # прод: все тикеры из CSV
  python main.py --data path/to/data.csv                      # один тикер
  python main.py --synthetic --rows 5000                      # тест без реальных данных
  python main.py --dir ... --tickers SBER,GAZP --quick        # быстрый прогон
"""
from __future__ import annotations

import argparse
import json
import logging
import sys
import time
from pathlib import Path

import numpy as np
import pandas as pd

from config import CONFIG, Config
from data_loader import DataLoader
from features import FeatureEngineer
from filters import FilterManager
from meta_model import MetaModel
from metrics import MetricsCalculator
from models import build_models, set_seed
from walk_forward import WalkForwardValidator

logging.basicConfig(level=logging.INFO,
                    format="[%(asctime)s] %(levelname)s %(name)s: %(message)s",
                    datefmt="%H:%M:%S")
logger = logging.getLogger("ai2.main")

MSK = "Europe/Moscow"


def forecast_path(df: pd.DataFrame, last_close: float, expected_return: float,
                  horizon: int) -> list[dict]:
    """Простой путь прогноза: линейная интерполяция от последнего бара к цели
    (expected_return за horizon) с затухающим шумом последней волатильности."""
    vol = float(df["close"].pct_change().tail(60).std() or 0.001)
    rng = np.random.default_rng(CONFIG.SEED)
    points = []
    for i in range(1, horizon + 1):
        frac = i / horizon
        drift = last_close * expected_return * frac
        noise = last_close * vol * np.sqrt(frac) * rng.normal(0, 0.3)
        # Время — всегда в МСК (+03:00): JS-график парсит строку текстово (slice),
        # UTC-строка уехала бы на 3 часа по оси X.
        t = (df.index[-1] + pd.Timedelta(minutes=15 * i)).tz_convert(MSK)
        points.append({"time": t.isoformat(), "price": round(last_close + drift + noise, 6)})
    return points


def predict_ticker(cfg: Config, df: pd.DataFrame, index_df=None) -> dict:
    """Полный цикл по одному тикеру: walk-forward → финальное обучение → прогноз.

    Returns:
        dict для predictions.json (direction/confidence/expected_return/…/forecast).
    """
    cfg = cfg
    fe = FeatureEngineer(cfg)
    full = fe.build_all(df.copy())
    if len(full) < 300:
        raise ValueError(f"мало данных после признаков: {len(full)}")
    feats = fe.feature_columns(full)
    # 1) Walk-forward (честная OOS-оценка; фолды с графиками в out/).
    wf = WalkForwardValidator(cfg)
    report = wf.run(df, index_df) if not getattr(cfg, "_skip_wf", False) else {"aggregate": {}}
    # 2) Финальная модель: обучаем на ВСЕХ данных, прогноз на будущее.
    cut = int(len(full) * 0.85)
    models = build_models(cfg)
    preds_val, preds_final = {}, {}
    X, y = full[feats].values, full["target"].values.astype(float)
    for mdl in models:
        mdl.fit(X[:cut], y[:cut], X[cut:], y[cut:])
        preds_final[mdl.name] = mdl.predict(X)  # прогноз последнего бара — последний элемент
        preds_val[mdl.name] = mdl.predict(X[cut:])
    meta = MetaModel(cfg.META_MODEL_TYPE, cfg.META_THRESHOLD)
    X_meta_val = meta.prepare_meta_features(preds_val)
    y_meta_val = meta.meta_label(y[cut:], cfg.COMMISSION_PCT, cfg.SLIPPAGE_PCT)
    meta.fit(X_meta_val, y_meta_val)
    X_meta_all = meta.prepare_meta_features(preds_final)
    meta_out = meta.predict(X_meta_all)
    last = meta_out.iloc[-1]
    fm = FilterManager()
    flags = fm.apply_all(full, equity=1e9, equity_day_start=1e9, trades_today=0, cfg=cfg)
    decided = meta.decide(meta_out, flags, hard_filters=cfg.HARD_FILTERS)
    final = decided.iloc[-1]
    rec = {
        "direction": int(final["direction"]),
        "confidence": round(float(last["confidence"]), 4),
        "expected_return": round(float(last["expected_return"]), 6),
        "risk_score": round(float(last["risk_score"]), 4),
        "position_size_hint": round(float(final["position_size_hint"]), 4),
        "signal_agreement": bool(last["signal_agreement"]),
        "meta_pass": bool(last["confidence"] >= cfg.META_THRESHOLD and final["direction"] != 0),
        "models": {k: round(float(v[-1]), 6) for k, v in preds_final.items()},
        "forecast": forecast_path(df, float(df["close"].iloc[-1]),
                                  float(last["expected_return"]), cfg.FORECAST_HORIZON),
        "filters": flags,
        "walk_forward": report.get("aggregate", {}),
    }
    return rec


def main() -> int:
    ap = argparse.ArgumentParser(description="ИИ2 — python-ансамбль прогноза акций")
    ap.add_argument("--data", help="CSV одного тикера (date,open,high,low,close,volume)")
    ap.add_argument("--dir", default="../ai_strategy_data/ai2/csv",
                    help="каталог CSV по тикерам (прод-режим)")
    ap.add_argument("--out", default="../ai_strategy_data/ai2/predictions.json",
                    help="файл прогнозов для движка Go")
    ap.add_argument("--tickers", default="", help="фильтр тикеров через запятую (по умолч. все)")
    ap.add_argument("--meta-threshold", type=float, default=CONFIG.META_THRESHOLD,
                    help="мин. уверенность мета-модели для сигнала (дефолт конфига 0.55; "
                         "0.6 — почти полная тишина, 0.52 — шире)")
    ap.add_argument("--hard-filters", action="store_true",
                    help="жёсткие фильтры: ADX/волатильность/объём зануляют сигнал "
                         "(по умолчанию мягко — режут только размер позиции)")
    ap.add_argument("--synthetic", action="store_true", help="синтетические данные (тест)")
    ap.add_argument("--rows", type=int, default=10000, help="строк синтетики")
    ap.add_argument("--train-days", type=int, default=CONFIG.TRAIN_SIZE_DAYS)
    ap.add_argument("--test-days", type=int, default=CONFIG.TEST_SIZE_DAYS)
    ap.add_argument("--step-days", type=int, default=CONFIG.STEP_DAYS)
    ap.add_argument("--quick", action="store_true", help="быстрый режим: без walk-forward")
    args = ap.parse_args()

    cfg = CONFIG
    cfg.TRAIN_SIZE_DAYS, cfg.TEST_SIZE_DAYS, cfg.STEP_DAYS = args.train_days, args.test_days, args.step_days
    cfg.META_THRESHOLD = args.meta_threshold
    cfg.HARD_FILTERS = args.hard_filters
    if args.quick:
        cfg.TRAIN_SIZE_DAYS, cfg.TEST_SIZE_DAYS, cfg.STEP_DAYS = 60, 20, 20
        cfg._skip_wf = True
        cfg.LGBM_PARAMS["n_estimators"] = 100
    set_seed(cfg.SEED)
    tickers = {t.strip().upper() for t in args.tickers.split(",") if t.strip()}

    datasets: dict[str, pd.DataFrame] = {}
    if args.synthetic:
        datasets["SYNTH"] = DataLoader.generate_synthetic_data(args.rows, seed=cfg.SEED)
    elif args.data:
        datasets[Path(args.data).stem.upper()] = DataLoader.load_csv(args.data)
    else:
        d = Path(args.dir)
        if not d.exists():
            logger.error("каталог CSV не существует: %s (запустите tradertip с --ai2 — он экспортирует)", d)
            return 1
        datasets = DataLoader.load_dir(d, tickers or None)
    if not datasets:
        logger.error("нет данных для обучения")
        return 1

    predictions: dict[str, dict] = {}
    t_start = time.time()
    for ticker, df in datasets.items():
        logger.info("=== %s: %d баров %s…%s ===", ticker, len(df),
                    df.index[0].date(), df.index[-1].date())
        try:
            rec = predict_ticker(cfg, df)
        except Exception as e:  # noqa: BLE001 — тикер не должен ронять прогон
            logger.exception("%s: прогноз не удался: %s", ticker, e)
            continue
        predictions[ticker] = rec
        mc = MetricsCalculator()
        mc.print_summary(rec.get("walk_forward", {}))
        logger.info("%s: direction=%d conf=%.2f exp=%.3f%% meta_pass=%s",
                    ticker, rec["direction"], rec["confidence"],
                    rec["expected_return"] * 100, rec["meta_pass"])
    out = {"generated_at": pd.Timestamp.now(tz=MSK).isoformat(),
           "timeframe": cfg.TIMEFRAME, "horizon": cfg.FORECAST_HORIZON,
           "tickers": predictions}
    out_path = Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    tmp = out_path.with_suffix(".tmp")
    tmp.write_text(json.dumps(out, ensure_ascii=False, indent=1), encoding="utf-8")
    tmp.replace(out_path)  # атомарная запись: движок не прочитает половину файла
    logger.info("готово: %d тикеров → %s (%s)", len(predictions), out_path,
                f"за {time.time() - t_start:.0f}с")
    return 0


if __name__ == "__main__":
    sys.exit(main())
