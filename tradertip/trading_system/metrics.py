"""Метрики качества торговли и визуализация (matplotlib с fallback)."""
from __future__ import annotations

import logging
from pathlib import Path
from typing import Optional

import numpy as np
import pandas as pd

logger = logging.getLogger("ai2.metrics")

try:
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt
    MPL_OK = True
except Exception:  # noqa: BLE001 — matplotlib опционален
    MPL_OK = False


class MetricsCalculator:
    """Расчёт метрик и графики по equity curve и журналу сделок."""

    def calculate(self, equity_curve: pd.Series, trades: pd.DataFrame,
                  bars_per_year: Optional[float] = None) -> dict:
        """Полный набор метрик (Sharpe/Sortino/MaxDD/Calmar/hit rate/expectancy…).

        Args:
            equity_curve: серия капитала по времени.
            trades: журнал сделок из Backtester.run().
            bars_per_year: баров в году для аннуализации (M15 сессия ≈ 96×252).
        Returns:
            dict метрик.
        """
        m: dict = {}
        if len(equity_curve) == 0:
            return {"total_trades": 0}
        if not np.isfinite(equity_curve).all() or (equity_curve <= 0).any():
            raise ValueError("equity must be finite and positive")
        initial = float(equity_curve.attrs.get("initial_capital", equity_curve.iloc[0]))
        if bars_per_year is None:
            daily = equity_curve.resample("D").last().ffill()
            rets = daily.pct_change()
            rets.iloc[0] = daily.iloc[0] / initial - 1
            rets = rets.dropna()
            annualization = 365.25
        else:
            if bars_per_year <= 0:
                raise ValueError("bars_per_year must be positive")
            rets = equity_curve.pct_change().dropna()
            annualization = bars_per_year
        m["total_return"] = float(equity_curve.iloc[-1] / initial - 1)
        elapsed = (equity_curve.index[-1] - equity_curve.index[0]).total_seconds() / 86400
        m["annual_return"] = (float(np.expm1(np.log1p(m["total_return"]) * 365.25 / elapsed))
                              if elapsed >= 30 else None)
        if rets.std() > 0:
            m["sharpe_ratio"] = float(rets.mean() / rets.std() * np.sqrt(annualization))
            downside = rets[rets < 0]
            m["sortino_ratio"] = (float(rets.mean() / downside.std() * np.sqrt(annualization))
                                  if len(downside) and downside.std() > 0 else 0.0)
        else:
            m["sharpe_ratio"] = m["sortino_ratio"] = 0.0
        roll_max = equity_curve.cummax().clip(lower=initial)
        dd = (equity_curve - roll_max) / roll_max
        m["max_drawdown"] = float(dd.min())
        m["calmar_ratio"] = (m["annual_return"] / abs(m["max_drawdown"])
                             if m["max_drawdown"] < 0 and m["annual_return"] is not None else None)
        if len(trades):
            wins = trades[trades["pnl"] > 0]
            losses = trades[trades["pnl"] < 0]
            m["total_trades"] = int(len(trades))
            m["hit_rate"] = float(len(wins) / len(trades))
            m["avg_win"] = float(wins["pnl"].mean()) if len(wins) else 0.0
            m["avg_loss"] = float(losses["pnl"].mean()) if len(losses) else 0.0
            gross_win = float(wins["pnl"].sum())
            gross_loss = abs(float(losses["pnl"].sum()))
            m["profit_factor"] = gross_win / gross_loss if gross_loss > 0 else None
            hold = (pd.to_datetime(trades["time_out"]) - pd.to_datetime(trades["time_in"]))
            m["avg_holding_period"] = float(hold.dt.total_seconds().mean() / 60)  # минут
            m["expectancy"] = float(trades["pnl"].mean())
        else:
            m.update({"total_trades": 0, "hit_rate": 0.0, "avg_win": 0.0, "avg_loss": 0.0,
                      "profit_factor": 0.0, "avg_holding_period": 0.0, "expectancy": 0.0})
        return m

    def plot_equity_curve(self, equity_curve: pd.Series, save_path: str = "equity.png") -> Optional[str]:
        """Equity curve + drawdown снизу; PNG (None, если matplotlib недоступен)."""
        if not MPL_OK or len(equity_curve) == 0:
            logger.info("matplotlib недоступен/нет данных — график equity не пишется")
            return None
        fig, (ax1, ax2) = plt.subplots(2, 1, figsize=(10, 7), sharex=True,
                                       gridspec_kw={"height_ratios": [3, 1]})
        ax1.plot(equity_curve.index, equity_curve.values, lw=1.2, color="#2e7d32")
        ax1.set_title("Equity curve")
        ax1.grid(alpha=0.3)
        dd = (equity_curve - equity_curve.cummax()) / equity_curve.cummax()
        ax2.fill_between(dd.index, dd.values, 0, color="#c62828", alpha=0.6)
        ax2.set_title("Drawdown")
        ax2.grid(alpha=0.3)
        fig.tight_layout()
        Path(save_path).parent.mkdir(parents=True, exist_ok=True)
        fig.savefig(save_path, dpi=120)
        plt.close(fig)
        logger.info("график equity: %s", save_path)
        return save_path

    def plot_trades(self, price_data: pd.DataFrame, trades: pd.DataFrame,
                    save_path: str = "trades.png") -> Optional[str]:
        """Цена с входами (зелёные стрелки) и выходами (красные)."""
        if not MPL_OK:
            return None
        fig, ax = plt.subplots(figsize=(11, 5))
        ax.plot(price_data.index, price_data["close"].values, lw=0.9, color="#1e88e5")
        if len(trades):
            ins = trades[trades["dir"] > 0]
            outs = trades[trades["dir"] < 0]
            if len(ins):
                ax.scatter(pd.to_datetime(ins["time_in"]), ins["entry"], marker="^",
                           color="#2e7d32", s=36, label="вход (long)")
            if len(outs):
                ax.scatter(pd.to_datetime(outs["time_in"]), outs["entry"], marker="v",
                           color="#c62828", s=36, label="вход (short)")
            ax.scatter(pd.to_datetime(trades["time_out"]), trades["exit"], marker="x",
                       color="#ef6c00", s=30, label="выход")
        ax.legend(loc="best", fontsize=8)
        ax.set_title("Сделки на графике цены")
        ax.grid(alpha=0.3)
        fig.tight_layout()
        Path(save_path).parent.mkdir(parents=True, exist_ok=True)
        fig.savefig(save_path, dpi=120)
        plt.close(fig)
        logger.info("график сделок: %s", save_path)
        return save_path

    def print_summary(self, metrics: dict) -> None:
        """Форматированный вывод метрик в консоль."""
        line = "─" * 46
        print(line)
        print(f"{'Метрика':<28}{'Значение':>16}")
        print(line)
        fmt = [
            ("total_return", "Итоговая доходность", lambda v: f"{v * 100:.2f}%"),
            ("annual_return", "Годовая доходность", lambda v: f"{v * 100:.2f}%"),
            ("sharpe_ratio", "Sharpe", lambda v: f"{v:.2f}"),
            ("sortino_ratio", "Sortino", lambda v: f"{v:.2f}"),
            ("max_drawdown", "Max drawdown", lambda v: f"{v * 100:.2f}%"),
            ("calmar_ratio", "Calmar", lambda v: f"{v:.2f}"),
            ("total_trades", "Сделок", lambda v: f"{int(v)}"),
            ("hit_rate", "Hit rate", lambda v: f"{v * 100:.1f}%"),
            ("avg_win", "Средний выигрыш", lambda v: f"{v:.2f} ₽"),
            ("avg_loss", "Средний проигрыш", lambda v: f"{v:.2f} ₽"),
            ("profit_factor", "Profit factor", lambda v: f"{v:.2f}"),
            ("avg_holding_period", "Ср. удержание, мин", lambda v: f"{v:.0f}"),
            ("expectancy", "Expectancy/сделку", lambda v: f"{v:.2f} ₽"),
        ]
        for key, title, f in fmt:
            if key in metrics and metrics[key] is not None:
                print(f"{title:<28}{f(metrics[key]):>16}")
        print(line)
