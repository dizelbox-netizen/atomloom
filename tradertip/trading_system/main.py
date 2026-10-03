"""Точка входа ИИ2: walk-forward валидация + прогноз в predictions.json для движка Go.

CLI:
  python main.py --dir ../ai_strategy_data/ai2/csv            # прод: все тикеры из CSV
  python main.py --data path/to/data.csv                      # один тикер
  python main.py --synthetic --rows 5000                      # тест без реальных данных
  python main.py --dir ... --tickers SBER,GAZP --quick        # быстрый прогон

ИСПРАВЛЕНО:
1. Прогноз только последнего бара (не in-sample).
2. meta_label вызывается с direction.
3. Per-bar фильтры.
4. Бэктест использует сырые цены.
"""
from __future__ import annotations

import argparse
import hashlib
import copy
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
from models import PathQuantiles, build_models, set_seed
from walk_forward import WalkForwardValidator

logging.basicConfig(level=logging.INFO,
                    format="[%(asctime)s] %(levelname)s %(name)s: %(message)s",
                    datefmt="%H:%M:%S")
logger = logging.getLogger("ai2.main")

MSK = "Europe/Moscow"


def build_path_from_nodes(last_time, last_close: float, nodes: dict,
                          vol: float = 0.002, seed_key: str = "",
                          step_min: int = 15, max_points: int = 48) -> list[dict]:
    """Путь прогноза из предсказаний по горизонтам.

    nodes — {горизонт (M15-баров): (lo, med, hi)} — квантильные доходности от
    последнего закрытия, предсказанные моделями (PathQuantiles). Узлы
    расставляются на времена last_time + 15м×h и соединяются кусочно-линейно.
    Между узлами — мост Брауна с масштабом vol (реализованная волатильность
    M15-бара тикера): путь проходит ТОЧНО через узлы, а между ними колеблется
    как реальная лента — без текстуры полилиния из 5 узлов выглядела
    неестественно прямой (претензия 02.10: «прогноз не похож на реальный ход»).
    Шум детерминирован по (тикер, день) — линия стабильна между перерисовками.
    Точки генерируются до горизонта max(nodes) в пределах текущего дня.
    """
    hs = sorted(h for h in nodes if isinstance(nodes[h], (tuple, list)) and len(nodes[h]) == 3)
    if not hs or last_close <= 0:
        return []
    keys = [0] + hs

    def interp(vals: dict, k: int) -> float:
        arr = [(0, 0.0)] + [(h, float(vals[h])) for h in hs]
        for (a, va), (b, vb) in zip(arr, arr[1:]):
            if a <= k <= b:
                return va if b == a else va + (vb - va) * (k - a) / (b - a)
        return arr[-1][1]

    lo_n = {h: nodes[h][0] for h in hs}
    med_n = {h: nodes[h][1] for h in hs}
    hi_n = {h: nodes[h][2] for h in hs}
    # мост Брауна между узлами: базовый шум + поправка, зануляющая его в узлах
    seed = int(hashlib.sha256(seed_key.encode()).hexdigest()[:8], 16) if seed_key else 42
    rng = np.random.default_rng(seed)
    bridge = np.zeros(max_points + 2)
    z = rng.normal(0.0, 1.0, max_points + 2)
    for k in range(1, len(bridge)):
        bridge[k] = bridge[k - 1] * 0.55 + z[k] * 0.832  # AR(1) с дисперсией ~1
    points = []
    for k in range(1, max_points + 1):
        if k > keys[-1]:
            break
        t = last_time + pd.Timedelta(minutes=step_min * k)
        if getattr(t, "date", None) is not None and t.date() != last_time.date():
            break  # за полночь — путь дня закончен
        # мост между окружающими узлами: на узле отклонение = 0
        k0 = max(x for x in keys if x <= k)
        k1 = min(x for x in keys if x > k) if any(x > k for x in keys) else k0
        w = (k - k0) / (k1 - k0) if k1 > k0 else 0.0
        dev = vol * (bridge[k] - w * bridge[k1] if k1 > k0 else 0.0)
        points.append({
            "time": t.tz_convert(MSK).isoformat(),
            "price": round(last_close * (1.0 + interp(med_n, k) + dev), 6),
            "lo": round(last_close * (1.0 + interp(lo_n, k) + dev), 6),
            "hi": round(last_close * (1.0 + interp(hi_n, k) + dev), 6),
        })
    return points


def predict_ticker(cfg: Config, df: pd.DataFrame, index_df=None, ticker: str = "") -> dict:
    """Полный цикл по одному тикеру: walk-forward -> финальное обучение -> прогноз."""
    fe = FeatureEngineer(cfg)
    full = fe.build_all(df.copy())
    if len(full) < 300:
        raise ValueError(f"мало данных после признаков: {len(full)}")
    feats = fe.feature_columns(full)

    # 1) Walk-forward (честная OOS-оценка). Окна сжимаются под реальную глубину истории:
    # полные окна (дефолт 365+30+30 дней) требуют ~425 дней данных — если их меньше,
    # split не даёт НИ ОДНОГО окна и валидация молча пропускается («ни одного окна»).
    wfcfg = cfg
    if not getattr(cfg, "_skip_wf", False):
        span_days = max(1, int((df.index[-1] - df.index[0]).total_seconds() // 86400))
        need = cfg.TRAIN_SIZE_DAYS + cfg.TEST_SIZE_DAYS + max(1, cfg.STEP_DAYS)
        if span_days < need:
            wfcfg = copy.copy(cfg)
            wfcfg.TRAIN_SIZE_DAYS = max(30, int(span_days * 0.7))
            wfcfg.TEST_SIZE_DAYS = max(7, int(span_days * 0.1))
            wfcfg.STEP_DAYS = wfcfg.TEST_SIZE_DAYS
            logger.info("история %d дн < нужных %d — окна walk-forward сжаты: %d/%d/%d дн",
                        span_days, need, wfcfg.TRAIN_SIZE_DAYS, wfcfg.TEST_SIZE_DAYS, wfcfg.STEP_DAYS)
    wf = WalkForwardValidator(wfcfg)
    report = wf.run(df, index_df) if not getattr(cfg, "_skip_wf", False) else {"aggregate": {}}

    # 2) Финальная модель: обучаем на 85%, прогноз на последний бар
    cut = int(len(full) * 0.85)
    models = build_models(cfg)
    preds_val, preds_final = {}, {}
    X, y = full[feats].values, full["target"].values.astype(float)
    for mdl in models:
        mdl.fit(X[:cut], y[:cut], X[cut:], y[cut:])
        # ИСПРАВЛЕНО: прогноз только последнего бара (не на всём X)
        preds_final[mdl.name] = mdl.predict(X[-1:])
        preds_val[mdl.name] = mdl.predict(X[cut:])

    # 2б) Многогоризонтный путь прогноза: по горизонтам {2,6,12,24,36}+гор.сигнала
    # обучаются медианные модели будущей доходности (PathQuantiles). Медиана
    # гор.сигнала входит в мета-ансамбль как ещё одна подмодель («path_q») —
    # другой лосс (quantile вместо rmse) добавляет разнообразие; медианы всех
    # горизонтов строят путь прогноза, OOS-остатки — конус неопределённости.
    closes_full = full["close_raw"].values.astype(float)
    pq = PathQuantiles(list(cfg.PATH_HORIZONS) + [cfg.FORECAST_HORIZON],
                       cfg.PATH_MODEL_PARAMS)
    pq.fit(X, closes_full, cut)
    pq.calibrate_bands(X, closes_full, cut)
    val_m = pq.validate(X, closes_full, cut)
    if val_m:
        logger.info("путь (val n=%d): %s", next(iter(val_m.values()))["n"],
                    " ".join(f"dir@{h}={m['dir']:.2f} skill@{h}={m['skill']:+.2f}"
                             for h, m in sorted(val_m.items())))
    pm = pq.predict_median(X[cut:], cfg.FORECAST_HORIZON)
    if pm is not None:
        preds_val["path_q"] = pm
        preds_final["path_q"] = pq.predict_median(X[-1:], cfg.FORECAST_HORIZON)

    # Мета-модель: обучаем на OOS-прогнозах (validation-часть)
    meta = MetaModel(cfg.META_MODEL_TYPE, cfg.META_THRESHOLD)
    X_meta_val = meta.prepare_meta_features(preds_val)
    # ИСПРАВЛЕНО: direction передаётся в meta_label
    dir_val = np.sign(X_meta_val["mean_pred"].values)
    y_meta_val = meta.meta_label(
        y[cut:], direction=dir_val,
        commission=cfg.COMMISSION_PCT, slippage=cfg.SLIPPAGE_PCT)
    meta.fit(X_meta_val, y_meta_val)

    # ИСПРАВЛЕНО: прогноз мета-модели только на последнем баре
    X_meta_last = meta.prepare_meta_features(preds_final)
    meta_out = meta.predict(X_meta_last)
    last = meta_out.iloc[-1]

    # ИСПРАВЛЕНО: per-bar фильтры на последнем баре
    fm = FilterManager()
    flags_df = fm.apply_all_per_bar(full, cfg)
    decided = meta.decide(meta_out, flags_df.tail(1), hard_filters=cfg.HARD_FILTERS)
    final = decided.iloc[-1]

    # Старый формат flags для predictions.json
    last_flags = flags_df.iloc[-1]
    flags_dict = {
        "allow_trade": bool(last_flags.get("allow_trade", True)),
        "size_multiplier": float(last_flags.get("size_multiplier", 1.0)),
    }

    # Узлы пути от моделей по горизонтам + ширина конуса на гор.сигнала
    # (path_uncertainty — доля: насколько широка полоса 10–90% относительно
    # цены; движок гейтит ИИ2-входы при слишком широком конусе).
    nodes = pq.predict_last_nodes(X[-1:])
    unc = 0.0
    hu = nodes.get(cfg.FORECAST_HORIZON)
    if hu and hu[1] > -0.9:
        unc = max(0.0, (hu[2] - hu[0]) / (1.0 + hu[1]))

    rec = {
        "direction": int(final["direction"]),
        "confidence": round(float(last["confidence"]), 4),
        "expected_return": round(float(last["expected_return"]), 6),
        "risk_score": round(float(last["risk_score"]), 4),
        "position_size_hint": round(float(final["position_size_hint"]), 4),
        "signal_agreement": bool(last["signal_agreement"]),
        "meta_pass": bool(last["confidence"] >= cfg.META_THRESHOLD and final["direction"] != 0),
        "models": {k: round(float(v[-1]), 6) for k, v in preds_final.items()},
        "forecast": build_path_from_nodes(
            df.index[-1], float(df["close"].iloc[-1]), nodes,
            vol=float(df["close"].pct_change().tail(96).std() or 0.002),
            seed_key=f"{df.index[-1].date()}:{ticker}",
        ),
        "path_uncertainty": round(float(unc), 4),
        "filters": flags_dict,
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
    ap.add_argument("--tickers", default="", help="фильтр тикеров через запятую")
    ap.add_argument("--meta-threshold", type=float, default=CONFIG.META_THRESHOLD,
                    help="мин. уверенность мета-модели для сигнала")
    ap.add_argument("--synthetic", action="store_true", help="синтетические данные")
    ap.add_argument("--rows", type=int, default=10000, help="строк синтетики")
    ap.add_argument("--quick", action="store_true", help="быстрый прогон (меньше окон)")
    ap.add_argument("--no-wf", action="store_true", help="пропустить walk-forward")
    ap.add_argument("--seed", type=int, default=CONFIG.SEED, help="seed")
    args = ap.parse_args()

    cfg = CONFIG
    cfg.META_THRESHOLD = args.meta_threshold
    cfg.SEED = args.seed
    cfg._skip_wf = args.no_wf or args.quick
    if args.quick:
        # Быстрый режим: без walk-forward и с укороченным LGBM — прогон 112 тикеров ~10-15 мин.
        cfg.LGBM_PARAMS["n_estimators"] = 100
        cfg.PATH_MODEL_PARAMS["n_estimators"] = 80
        logger.info("быстрый режим: walk-forward пропущен, LGBM n_estimators=100, путь 80")
    set_seed(cfg.SEED)

    if args.synthetic:
        logger.info("режим: синтетика (%d строк)", args.rows)
        df = DataLoader.generate_synthetic_data(args.rows, seed=cfg.SEED)
        results = {"SYNTH": predict_ticker(cfg, df, ticker="SYNTH")}
    elif args.data:
        logger.info("режим: один CSV %s", args.data)
        df = DataLoader.load_csv(args.data)
        name = Path(args.data).stem.upper()
        results = {name: predict_ticker(cfg, df, ticker=name)}
    elif args.dir:
        d = Path(args.dir)
        if not d.is_dir():
            logger.error("каталог не найден: %s", d)
            return 1
        tickers = [t.strip().upper() for t in args.tickers.split(",") if t.strip()] if args.tickers else None
        data = DataLoader.load_dir(str(d), tickers)
        if not data:
            logger.error("нет данных в %s", d)
            return 1
        results = {}
        for name, df in data.items():
            try:
                results[name] = predict_ticker(cfg, df, ticker=name)
            except Exception as e:
                logger.exception("%s: %s", name, e)
    else:
        ap.print_help()
        return 1

    if not results:
        logger.error("ни один тикер не дал прогноза — predictions.json НЕ перезаписываю (остался прежний)")
        return 1
    # Формат для движка Go (AI2, main_ai2.go): обёртка с generated_at/timeframe/horizon,
    # тикеры — в ключе "tickers". Запись атомарная (tmp → replace), иначе движок может
    # прочитать полфайла.
    out = {
        "generated_at": pd.Timestamp.now(tz=MSK).isoformat(),
        "timeframe": cfg.TIMEFRAME,
        "horizon": cfg.FORECAST_HORIZON,
        "tickers": results,
    }
    out_path = Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    tmp = out_path.with_suffix(".tmp")
    tmp.write_text(json.dumps(out, ensure_ascii=False, indent=1), encoding="utf-8")
    tmp.replace(out_path)
    logger.info("прогноз записан: %s (%d тикеров)", out_path, len(results))

    # Краткий вывод в консоль
    for name, rec in results.items():
        dir_str = {1: "BUY", -1: "SELL", 0: "HOLD"}[rec["direction"]]
        logger.info("%s: %s conf=%.3f ret=%.4f%% size=%.2f",
                    name, dir_str, rec["confidence"],
                    rec["expected_return"] * 100, rec["position_size_hint"])
    return 0


if __name__ == "__main__":
    sys.exit(main())
