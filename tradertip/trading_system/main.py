"""Точка входа ИИ2: walk-forward валидация + прогноз в predictions.json для движка Go.

CLI:
  python main.py --dir ../ai_strategy_data/ai2/csv-complete   # прод: все тикеры из CSV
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
from concurrent.futures import ProcessPoolExecutor, as_completed
import copy
from itertools import zip_longest
import logging
from multiprocessing import get_context
import os
import sys
from pathlib import Path

import numpy as np
import pandas as pd

from config import CONFIG, Config
from data_loader import COMPLETE_M15_CONTRACT, SANDBOX_ISS_M15_CONTRACT, DataLoader
from features import FeatureEngineer
from fit_cache import fit_models
from filters import FilterManager
from meta_model import MetaModel
from models import PathQuantiles, build_models, set_seed
from path_fit_cache import fit_path_models
from walk_forward import WalkForwardValidator
from validation import split_training, predict_at
from entry_regimes import EntryRegimeFilter
from publication import ARCHIVE_TICKER, publish_input_status, publish_prediction, read_predictions

logging.basicConfig(level=logging.INFO,
                    format="[%(asctime)s] %(levelname)s %(name)s: %(message)s",
                    datefmt="%H:%M:%S")
logger = logging.getLogger("ai2.main")

MSK = "Europe/Moscow"
MIN_LABELED_ROWS = 300
MIN_ENTRY_WINDOWS = 3
MIN_ENTRY_TRADES = 100


class PredictionUnavailable(ValueError):
    def __init__(self, issue, detail):
        super().__init__(detail)
        self.issue = issue


def build_path_from_nodes(last_time, last_close: float, nodes: dict,
                          step_min: int = 15) -> tuple[list[dict], str]:
    """Publish discrete price estimates and distinguish why none can be shown."""
    if not nodes:
        return [], "no_verified_horizons"
    if not np.isfinite(last_close) or last_close <= 0:
        return [], "invalid_forecast_values"
    last_time = last_time.tz_convert(MSK)
    points = []
    outside_day = False
    for horizon, (lo, median, hi) in sorted(nodes.items()):
        if horizon <= 0 or not np.isfinite([lo, median, hi]).all() or not -1 < lo <= median <= hi:
            continue
        low_price, price, high_price = [round(last_close * (1.0 + r), 6) for r in (lo, median, hi)]
        if low_price <= 0 or not np.isfinite([low_price, price, high_price]).all():
            continue
        at = last_time + pd.Timedelta(minutes=step_min * horizon)
        if at.date() != last_time.date():
            outside_day = True
            continue
        points.append({
            "time": at.isoformat(),
            "price": price,
            "lo": low_price,
            "hi": high_price,
        })
    if points:
        return points, "passed"
    return [], "outside_observation_day" if outside_day else "invalid_forecast_values"


def screen_entry(cfg, report, verified_input, confidence, direction, regime_blocked, regime_reason, market_blocked):
    aggregate = report.get("aggregate", {})
    windows = aggregate.get("n_windows", 0)
    trades = aggregate.get("total_trades", 0)
    net = aggregate.get("compounded_return", 0.)
    status = report.get("status")
    if not verified_input:
        reason = "input_coverage_unconfirmed"
    elif status != "complete":
        reason = {"skipped": "walk_forward_skipped", "insufficient_data": "walk_forward_insufficient_data",
                  "failed": "walk_forward_failed"}.get(status, "walk_forward_unavailable")
    elif not np.isfinite(confidence) or not confidence >= cfg.META_THRESHOLD:
        reason = "confidence_below_threshold"
    elif regime_blocked:
        reason = ("regime_negative" if regime_reason == "historically negative long return after costs"
                  else "regime_insufficient_history")
    elif market_blocked:
        reason = "market_filter"
    elif direction == 0:
        reason = "no_direction"
    elif windows < MIN_ENTRY_WINDOWS:
        reason = "too_few_windows"
    elif trades < MIN_ENTRY_TRADES:
        reason = "too_few_trades"
    elif not np.isfinite(net) or net <= 0:
        reason = "nonpositive_return"
    else:
        reason = "passed"
    return {"reason": reason, "confidence_threshold": cfg.META_THRESHOLD,
            "windows": int(windows), "minimum_windows": MIN_ENTRY_WINDOWS, "trades": int(trades),
            "minimum_trades": MIN_ENTRY_TRADES, "compounded_return": float(net) if np.isfinite(net) else 0.}


def predict_ticker(cfg: Config, df: pd.DataFrame, index_df=None, ticker: str = "", *, fit_cache=None) -> dict:
    """Полный цикл по одному тикеру: walk-forward -> финальное обучение -> прогноз."""
    fe = FeatureEngineer(cfg)
    features = fe.build_features(df, index_df)
    if features.empty or features.index[-1] != df.index[-1]:
        raise PredictionUnavailable("prediction_features_missing", "latest market bar has no valid feature vector")
    input_contract = df.attrs.get("source_contract", "")
    fit_history = df
    if input_contract == SANDBOX_ISS_M15_CONTRACT:
        # The chart's fit, interval calibration and error estimate use past
        # sessions. Today's closed bars supply features for inference only.
        session_start = df.index[-1].tz_convert(MSK).normalize()
        fit_history = df.loc[df.index < session_start]
    full = fe.label_features(features, fit_history)
    if len(full) < MIN_LABELED_ROWS:
        raise PredictionUnavailable("prediction_insufficient_training", f"мало данных после признаков: {len(full)}")
    feats = fe.feature_columns(full)

    # 1) Walk-forward (честная OOS-оценка). Окна сжимаются под реальную глубину истории:
    # полные окна (дефолт 365+30+30 дней) требуют ~425 дней данных — если их меньше,
    # split не даёт НИ ОДНОГО окна и валидация молча пропускается («ни одного окна»).
    wfcfg = cfg
    if not getattr(cfg, "_skip_wf", False):
        span_days = max(1, int((fit_history.index[-1] - fit_history.index[0]).total_seconds() // 86400))
        need = cfg.TRAIN_SIZE_DAYS + cfg.TEST_SIZE_DAYS + max(1, cfg.STEP_DAYS)
        if span_days < need:
            wfcfg = copy.copy(cfg)
            wfcfg.TRAIN_SIZE_DAYS = max(30, int(span_days * 0.7))
            wfcfg.TEST_SIZE_DAYS = max(7, int(span_days * 0.1))
            wfcfg.STEP_DAYS = wfcfg.TEST_SIZE_DAYS
            logger.info("история %d дн < нужных %d — окна walk-forward сжаты: %d/%d/%d дн",
                        span_days, need, wfcfg.TRAIN_SIZE_DAYS, wfcfg.TEST_SIZE_DAYS, wfcfg.STEP_DAYS)
    wf = WalkForwardValidator(wfcfg)
    report = wf.run(fit_history, index_df) if not getattr(cfg, "_skip_wf", False) else {"status": "skipped", "aggregate": {}}

    # Three disjoint partitions: model fit, early stopping, meta calibration.
    fit, validation, calibration = split_training(full)
    models = build_models(cfg)
    preds_val, preds_final = {}, {}
    latest = features.index[-1:]
    observations = calibration.index.append(latest)
    model_features = features[feats]
    train_values = fit[feats].to_numpy()
    validation_values = validation[feats].to_numpy()
    fit_models(models, cfg, feats, (train_values, fit.target.values, validation_values,
                                   validation.target.values), fit_cache)
    for mdl in models:
        predictions = predict_at(mdl, model_features, observations)
        preds_val[mdl.name] = predictions[:-1]
        preds_final[mdl.name] = predictions[-1:]

    # Forecast paths are diagnostics. They do not vote in the trading ensemble:
    # walk-forward must evaluate exactly the ensemble that issues the signal.
    # Preserve raw bar positions: missing feature rows must not compress horizons.
    X = features[feats].reindex(df.index).to_numpy(dtype=float)
    cut = int(fit_history.index.searchsorted(validation.index[0]))
    step = pd.Timedelta(cfg.TIMEFRAME)
    pq = PathQuantiles(list(cfg.PATH_HORIZONS) + [cfg.FORECAST_HORIZON], cfg.PATH_MODEL_PARAMS,
                       fit_history.index, step)
    history_closes = fit_history["close"].to_numpy(dtype=float)
    history_features = X[:len(fit_history)]
    evaluation_cut = int(fit_history.index.searchsorted(calibration.index[0]))
    path_cache = None
    if fit_cache is not None and input_contract == SANDBOX_ISS_M15_CONTRACT:
        path_cache = fit_cache.with_suffix(".quantiles")
    fit_path_models(pq, feats, history_features, history_closes, cut, path_cache)
    pq.calibrate_bands(history_features, history_closes, cut, evaluation_cut)
    quality = pq.validate(history_features, history_closes, evaluation_cut)

    # Мета-модель: обучаем на OOS-прогнозах (validation-часть)
    meta = MetaModel(cfg.META_MODEL_TYPE, cfg.META_THRESHOLD)
    X_meta_val = meta.prepare_meta_features(preds_val, calibration.index)
    # ИСПРАВЛЕНО: direction передаётся в meta_label
    dir_val = np.sign(X_meta_val["mean_pred"].values)
    y_meta_val = meta.meta_label(
        calibration.future_return.values, direction=dir_val,
        commission=cfg.COMMISSION_PCT, slippage=cfg.SLIPPAGE_PCT)
    meta.fit(X_meta_val, y_meta_val)

    # ИСПРАВЛЕНО: прогноз мета-модели только на последнем баре
    X_meta_last = meta.prepare_meta_features(preds_final, latest)
    meta_out = meta.predict(X_meta_last)
    last = meta_out.iloc[-1]

    # ИСПРАВЛЕНО: per-bar фильтры на последнем баре
    fm = FilterManager()
    flags_df = fm.apply_all_per_bar(features, cfg)
    decided = meta.decide(meta_out, flags_df.tail(1), hard_filters=cfg.HARD_FILTERS)
    regime = EntryRegimeFilter(cfg.FORECAST_HORIZON, cfg.COMMISSION_PCT, cfg.SLIPPAGE_PCT,
                               bar_step=step if cfg.CONTINUOUS_LABELS else None)
    regime.fit(df.loc[:fit.index[-1]])
    veto = regime.evaluate(df).loc[latest]
    regime_blocked = decided["direction"].iloc[-1] > 0 and veto.no_buy.iloc[-1]
    decided = regime.apply(decided, veto)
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
    unc = -1.0
    hu = nodes.get(cfg.FORECAST_HORIZON)
    if hu and hu[1] > -0.9:
        unc = max(0.0, (hu[2] - hu[0]) / (1.0 + hu[1]))

    known_at = features.index[-1] + step
    step_minutes = int(step / pd.Timedelta(minutes=1))
    screened = {h: node for h, node in nodes.items() if quality[h]["status"] == "passed"}
    same_day = known_at.tz_convert(MSK).date() == features.index[-1].tz_convert(MSK).date()
    source_close = float(df["close"].iloc[-1])
    path, issue = build_path_from_nodes(known_at, source_close, screened, step_minutes)
    if not same_day and issue == "passed":
        path, issue = [], "outside_observation_day"
    verified_input = input_contract == COMPLETE_M15_CONTRACT and step_minutes == 15
    verified_chart = (verified_input or input_contract == SANDBOX_ISS_M15_CONTRACT) and step_minutes == 15
    if not verified_chart:
        path, issue = [], "input_coverage_unconfirmed"
    entry_check = screen_entry(cfg, report, verified_input, last["confidence"], final["direction"],
                               regime_blocked, veto.reason.iloc[-1],
                               cfg.HARD_FILTERS and not flags_dict["allow_trade"] and last["direction"] != 0)
    if verified_chart and not verified_input:
        entry_check["reason"] = "sandbox_independent_review_required"
    rec = {
        "schema_version": "causal-v2",
        "source_bar": features.index[-1].isoformat(),
        "as_of": known_at.isoformat(),
        "validation_status": report.get("status", "unvalidated") if verified_input else "unvalidated",
        "execution_approval": "research_only",  # A successful run is not profitability approval.
        "no_buy": bool(veto.no_buy.iloc[-1]),
        "no_buy_reason": str(veto.reason.iloc[-1]),
        "regime": str(veto.regime.iloc[-1]),
        "regime_version": regime.VERSION,
        "regime_trained_until": regime.trained_until.isoformat(),
        "valid_until": (known_at + pd.Timedelta(cfg.TIMEFRAME) * 2).isoformat(),
        "historical_no_buy_periods": [p for w in report.get("windows", []) for p in w.get("no_buy_periods", [])],
        "direction": int(final["direction"]),
        "confidence": round(float(last["confidence"]), 4),
        "expected_return": round(float(last["expected_return"]), 6),
        "expected_return_horizon_minutes": cfg.FORECAST_HORIZON * step_minutes,
        "source_close": source_close,
        "risk_score": round(float(last["risk_score"]), 4),
        "position_size_hint": round(float(final["position_size_hint"]), 4),
        "signal_agreement": bool(last["signal_agreement"]),
        "meta_pass": entry_check["reason"] == "passed",
        "entry_check": entry_check,
        "models": {k: round(float(v[-1]), 6) for k, v in preds_final.items()},
        "forecast": path,
        "forecast_quality": {"status": issue, "input_contract": input_contract,
                             "interval_minutes": step_minutes, "horizons": quality},
        "path_uncertainty": round(float(unc), 4),
        "filters": flags_dict,
        "walk_forward": report.get("aggregate", {}),
    }
    if verified_chart and not verified_input and same_day:
        market_nodes = pq.predict_market_nodes(X[-1:], nodes)
        market_path, _ = build_path_from_nodes(known_at, source_close, market_nodes, step_minutes)
        if market_path:
            rec["market_research_path"] = [{"time": p["time"], "price": p["price"]} for p in market_path]
    return rec


def main() -> int:
    ap = argparse.ArgumentParser(description="ИИ2 — python-ансамбль прогноза акций")
    ap.add_argument("--data", help="CSV одного тикера (date,open,high,low,close,volume)")
    ap.add_argument("--dir", default="../ai_strategy_data/ai2/csv-complete",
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
    ap.add_argument("--follow-closed", action="store_true", help="обновлять только прогнозы по новым своевременным M15")
    ap.add_argument("--sandbox-research-dir", help="проверенный архив ISS и свежие M15 Sandbox для графиков")
    ap.add_argument("--sandbox-workers", type=int, choices=range(1, 7), default=1,
                    help="число параллельных расчётов для графиков Sandbox и движка")
    ap.add_argument("--sandbox-reuse-fit", action="store_true",
                    help="использовать сохранённые веса ИИ2 для графиков Sandbox при совпадении входов обучения")
    ap.add_argument("--sandbox-range", action="store_true",
                    help="сохранять проверочные диапазоны цены по новым свечам Sandbox")
    ap.add_argument("--sandbox-range-only", action="store_true",
                    help="опубликовать диапазоны Sandbox без расчёта сигналов ансамбля")
    ap.add_argument("--seed", type=int, default=CONFIG.SEED, help="seed")
    args = ap.parse_args()
    if args.follow_closed and (args.synthetic or args.data):
        ap.error("--follow-closed требует каталога M15")
    if args.sandbox_research_dir and not args.follow_closed:
        ap.error("--sandbox-research-dir требует --follow-closed")
    if args.sandbox_reuse_fit and not args.sandbox_research_dir:
        ap.error("--sandbox-reuse-fit требует --sandbox-research-dir")
    if args.sandbox_range and not args.sandbox_research_dir:
        ap.error("--sandbox-range требует --sandbox-research-dir")
    if args.sandbox_range_only and not args.sandbox_range:
        ap.error("--sandbox-range-only требует --sandbox-range")

    cfg = copy.deepcopy(CONFIG)
    cfg.CONTINUOUS_LABELS = True
    cfg.META_THRESHOLD = args.meta_threshold
    cfg.SEED = args.seed
    cfg._skip_wf = args.no_wf or args.quick
    if args.quick:
        # Быстрый режим: без walk-forward и с укороченным LGBM — прогон 112 тикеров ~10-15 мин.
        cfg.LGBM_PARAMS["n_estimators"] = 100
        cfg.LGBM_PARAMS["n_jobs"] = 1
        cfg.PATH_MODEL_PARAMS["n_estimators"] = 80
        cfg.PATH_MODEL_PARAMS["n_jobs"] = 1
        logger.info("быстрый режим: walk-forward пропущен, LGBM n_estimators=100, путь 80")
    set_seed(cfg.SEED)
    out_path = Path(args.out)

    if args.synthetic:
        logger.info("режим: синтетика (%d строк)", args.rows)
        df = DataLoader.generate_synthetic_data(args.rows, seed=cfg.SEED)
        predict_and_publish(cfg, df, "SYNTH", out_path, merge=False)
    elif args.data:
        logger.info("режим: один CSV %s", args.data)
        df = DataLoader.load_csv(args.data)
        name = Path(args.data).stem.upper()
        predict_and_publish(cfg, df, name, out_path, merge=False)
    elif args.dir:
        d = Path(args.dir)
        sandbox = Path(args.sandbox_research_dir) if args.sandbox_research_dir else None
        if not d.is_dir() and (sandbox is None or not sandbox.is_dir()):
            logger.error("каталог не найден: %s", d)
            return 1
        tickers = {t.strip().upper() for t in args.tickers.split(",") if t.strip()}
        if sandbox is not None:
            if args.sandbox_range:
                evening_path = Path(__file__).resolve().parent / "range-evening.json"
                if evening_path.is_file():
                    try:
                        from evening_range import EveningRange
                        from prospective_range import observe, read_calendar_snapshot

                        evening = EveningRange(evening_path.read_bytes())
                        if evening.active(pd.Timestamp.now(tz=MSK)):
                            calendar = read_calendar_snapshot(os.getenv("TRADERTIP_AI2_RANGE_CALENDAR", ""))
                            selected = tickers & evening.coefficients.keys() if tickers else set(evening.coefficients)
                            if selected:
                                check = observe(evening, sandbox, out_path.with_suffix(".sandbox.range-evening"), selected, calendar)
                                logger.info("Вечерний диапазон ИИ2: %d новых публикаций, %d причин пропуска",
                                            check["published"], len(check["issues"]))
                    except Exception:
                        logger.exception("Не удалось сохранить вечерний диапазон ИИ2")
                try:
                    from prospective_range import Candidate, observe, read_calendar_snapshot

                    candidate = Candidate(Path(__file__).resolve().parent)
                    calendar = read_calendar_snapshot(os.getenv("TRADERTIP_AI2_RANGE_CALENDAR", ""))
                    check = observe(candidate, sandbox, out_path.with_suffix(".sandbox.range"), tickers, calendar)
                    logger.info("Диапазон ИИ2: %d новых наблюдений, %d причин отсутствия расчёта",
                                check["published"], len(check["issues"]))
                except Exception:
                    logger.exception("Не удалось сохранить проверочные диапазоны ИИ2")
                    if args.sandbox_range_only:
                        return 1
                if args.sandbox_range_only:
                    return 0
            chart_path = out_path.with_suffix(".sandbox.json")
            cache_dir = chart_path.with_suffix(".fit") if args.sandbox_reuse_fit else None
            if args.sandbox_workers > 1:
                predict_closed_sources(cfg, d, out_path, sandbox, chart_path, tickers, args.sandbox_workers, cache_dir)
                return 0
            predict_directory(cfg, sandbox, chart_path, tickers, follow_closed=True,
                              sandbox_input=True, cache_dir=cache_dir)
        published = predict_directory(cfg, d, out_path, tickers, follow_closed=args.follow_closed)
        if args.follow_closed:
            return 0
        if published == 0:
            logger.error("нет новых расчётов в %s", d)
            return 1
    else:
        ap.print_help()
        return 1

    return 0


def prediction_files(directory, tickers):
    return [path for path in sorted(directory.glob("*.csv")) if not tickers or path.stem.upper() in tickers]


def publish_directory_status(out_path, published, issues):
    publish_input_status(out_path, issues)
    logger.info("ИИ2 (%s): %d новых публикаций, %d причин отсутствия расчёта",
                out_path.name, published, len(issues))


def predict_closed_sources(cfg, complete_dir, out_path, sandbox_dir, chart_path, tickers, workers, cache_dir=None):
    now = pd.Timestamp.now(tz=MSK)
    complete = prediction_files(complete_dir, tickers)
    sandbox = prediction_files(sandbox_dir, tickers)
    remaining = {out_path: len(complete), chart_path: len(sandbox)}
    issues = {output: {} for output in remaining}
    published = dict.fromkeys(remaining, 0)
    previous = {output: read_predictions(output, cfg.TIMEFRAME, cfg.FORECAST_HORIZON, now)
                for output in remaining}
    for output, count in remaining.items():
        if not count:
            publish_directory_status(output, 0, {})
    if not (complete or sandbox):
        return

    # Torch and NumPy use process-wide random seeds. Share one pool between
    # the two streams, alternating sources so either can publish first.
    with ProcessPoolExecutor(min(workers, sum(remaining.values())), mp_context=get_context("spawn")) as executor:
        pending = {}
        for complete_file, sandbox_file in zip_longest(complete, sandbox):
            for path, output, sandbox_input in ((complete_file, out_path, False), (sandbox_file, chart_path, True)):
                if path is None:
                    continue
                name = path.stem.upper()
                job = executor.submit(fit_closed_file, cfg, path, previous[output].get(name),
                                      sandbox_input, cache_dir if sandbox_input else None)
                pending[job] = (output, name)
        for job in as_completed(pending):
            output, name = pending[job]
            try:
                record, issue, detail = job.result()
                if issue:
                    issues[output][name] = issue
                    logger.info("%s: %s", name, detail)
                published[output] += write_prediction(cfg, name, output, record, merge=True, require_fresh=True)
            except Exception as e:
                issues[output][name] = "prediction_calculation_failed"
                logger.exception("%s: %s", name, e)
            remaining[output] -= 1
            if not remaining[output]:
                publish_directory_status(output, published[output], issues[output])


def predict_directory(cfg, directory, out_path, tickers, *, follow_closed, sandbox_input=False, cache_dir=None):
    previous = read_predictions(out_path, cfg.TIMEFRAME, cfg.FORECAST_HORIZON, pd.Timestamp.now(tz=MSK)) if follow_closed else {}
    published = 0
    issues = {}
    for path in prediction_files(directory, tickers):
        name = path.stem.upper()
        try:
            frame = DataLoader.load_csv(str(path))
            published += predict_and_publish(cfg, frame, name, out_path, merge=True,
                                              follow_closed=follow_closed, previous=previous.get(name),
                                              sandbox_input=sandbox_input, cache_dir=cache_dir)
        except PredictionUnavailable as e:
            issues[name] = e.issue
            logger.info("%s: %s", name, e)
        except Exception as e:
            issues[name] = "prediction_calculation_failed"
            logger.exception("%s: %s", name, e)
    if follow_closed:
        publish_directory_status(out_path, published, issues)
    return published


def predict_and_publish(cfg, frame, ticker, out_path, *, merge, follow_closed=False,
                        previous=None, sandbox_input=False, cache_dir=None) -> bool:
    record = prepare_prediction(cfg, frame, ticker, follow_closed=follow_closed,
                                previous=previous, sandbox_input=sandbox_input, cache_dir=cache_dir)
    return write_prediction(cfg, ticker, out_path, record, merge=merge, require_fresh=follow_closed)


def fit_closed_file(cfg, path, previous, sandbox_input, cache_dir=None):
    try:
        frame = DataLoader.load_csv(str(path))
        record = prepare_prediction(cfg, frame, path.stem.upper(), follow_closed=True,
                                    previous=previous, sandbox_input=sandbox_input, cache_dir=cache_dir)
    except PredictionUnavailable as e:
        return None, e.issue, str(e)
    return record, "", ""


def prepare_prediction(cfg, frame, ticker, *, follow_closed, previous, sandbox_input, cache_dir=None):
    # The exporter can still be assembling the last bucket when the model reads
    # its atomic snapshot. A known OHLC prefix is not a closed observation.
    now = pd.Timestamp.now(tz=MSK)
    step = pd.Timedelta(cfg.TIMEFRAME)
    closed = frame.loc[frame.index + step <= now]
    if follow_closed:
        expected = SANDBOX_ISS_M15_CONTRACT if sandbox_input else COMPLETE_M15_CONTRACT
        if frame.attrs.get("source_contract") != expected or step != pd.Timedelta(minutes=15):
            raise PredictionUnavailable("prediction_input_coverage_unconfirmed", "полнота закрытых M15 не подтверждена")
    if len(closed) < MIN_LABELED_ROWS:
        raise PredictionUnavailable("prediction_insufficient_history",
                                    f"мало закрытых свечей: {len(closed)} (для обучения нужно от {MIN_LABELED_ROWS})")
    if follow_closed:
        latest_close = closed.index[-1] + step
        if now >= latest_close + 2 * step:
            raise PredictionUnavailable("prediction_input_stale", f"последняя полная M15 закрылась в {latest_close.tz_convert(MSK):%H:%M} МСК")
        if previous and pd.Timestamp(previous["as_of"]) >= latest_close:
            return None
    if sandbox_input and cache_dir is not None and ARCHIVE_TICKER.fullmatch(ticker):
        return predict_ticker(cfg, closed, ticker=ticker, fit_cache=cache_dir / (ticker + ".bin"))
    return predict_ticker(cfg, closed, ticker=ticker)


def write_prediction(cfg, ticker, out_path, rec, *, merge, require_fresh):
    if rec is None:
        return False
    published = publish_prediction(out_path, cfg.TIMEFRAME, cfg.FORECAST_HORIZON, ticker, rec,
                                   merge=merge, require_fresh=require_fresh)
    if published:
        direction = {1: "BUY", -1: "SELL", 0: "HOLD"}[rec["direction"]]
        logger.info("%s: %s conf=%.3f ret=%.4f%% size=%.2f, прогноз записан в %s",
                    ticker, direction, rec["confidence"], rec["expected_return"] * 100,
                    rec["position_size_hint"], out_path)
    return published


if __name__ == "__main__":
    sys.exit(main())
