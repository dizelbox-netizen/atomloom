package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"
	"tradertip/internal/broker"
)

// Файл web_orders.go — заявки и режимы: список заявок, переключение авто/ручного,
// шорты, подтверждение/отмена/очистка заявок.

type ordersResp struct {
	Manual     bool            `json:"manual"` // подтверждать заявки вручную
	Short      bool            `json:"short"`  // разрешена маржинальная торговля (шорты)
	Live       bool            `json:"live"`
	TradeOn    bool            `json:"tradeOn"`    // автоторговля запущена (--trade)
	MarketOpen bool            `json:"marketOpen"` // биржа MOEX сейчас в торговые часы
	Status     string          `json:"status"`     // почему заявки (не) создаются
	Pending    []*PendingOrder `json:"pending"`    // предложенные (ждут подтверждения)
	Orders     []*orderView    `json:"orders"`     // заявки сессии + связка с портфелем
	Recent     []broker.Entry  `json:"recent"`     // последние события журнала
}

type orderView struct {
	*PendingOrder
	PfAvg float64 `json:"pfAvg,omitempty"` // средняя цена покупки тикера в портфеле
	// DeltaTotal/DeltaPct без omitempty: при значении 0 поле не должно пропадать из JSON —
	// JS берёт их как числа (иначе undefined ломал рендер блока «Заявки» через fmtNum).
	DeltaTotal float64 `json:"deltaTotal"` // дельта общей суммы (цена заявки − портфель) × кол-во
	DeltaPct   float64 `json:"deltaPct"`   // относительная дельта к портфельной цене, %
	// ProtectPct — настроенная надбавка защитной продажи (доля): показывается в бейдже
	// защитной заявки, когда pfAvg недоступен на живом счёте.
	ProtectPct float64 `json:"protectPct,omitempty"`
}

func enrichOrders(orders []*PendingOrder, positions []Position, protectPct float64) []*orderView {
	out := make([]*orderView, 0, len(orders))
	for _, p := range orders {
		v := &orderView{PendingOrder: p}
		if p.Protect {
			v.ProtectPct = protectPct
		}
		if p.Price > 0 {
			avg := avgFor(positions, p.Ticker)
			if avg > 0 {
				v.PfAvg = avg
				v.DeltaTotal = (p.Price - avg) * float64(p.Shares)
				v.DeltaPct = (p.Price/avg - 1) * 100
			}
		}
		out = append(out, v)
	}
	return out
}

func tradeStatus(eng *Engine, marketOpen bool) string {
	switch {
	case eng == nil:
		return "автоторговля не запущена — добавьте --trade, чтобы заявки создавались"
	case !marketOpen:
		return "рынок закрыт — покупки только в торговые часы МСК 10:00–22:45"
	case eng.RiskState().Halted:
		return "пауза по риску: " + eng.RiskState().HaltReason
	case eng.Manual():
		return "режим «вручную»: сигналы создают «предложенные» заявки — подтверждайте их в этой карточке"
	default:
		return "автоторговля готова: заявки по сигналам будут создаваться"
	}
}

func (d *dashboard) apiOrdersHandler(w http.ResponseWriter, r *http.Request) {
	open := d.marketOpen()
	resp := ordersResp{Live: d.liveBroker(), MarketOpen: open, Status: tradeStatus(d.eng, open)}
	if d.eng != nil {
		resp.TradeOn = true
		resp.Manual = d.eng.Manual()
		resp.Short = d.eng.ShortEnabled()
		resp.Pending = d.eng.PendingOrders()
		// Новейшие заявки — сверху; исполненные старше минуты скрываем из списка
		// (в памяти движка и в журнале они остаются — просто не отдаются в UI).
		// Среднюю цену тикера для столбца «Портфель» берём из источника истины: на живом
		// счёте — из API брокера (portfolio.json может не содержать позицию), иначе из
		// локального портфеля.
		var positions []Position
		if d.liveBroker() {
			if ps, err := d.br.Positions(); err == nil {
				positions = toMainPositions(ps)
			}
		} else if d.pf != nil {
			positions = d.pf.Snapshot()
		}
		resp.Orders = enrichOrders(recentOrders(d.eng.Orders(), time.Now()), positions, d.eng.ProtectPct())
	}
	if d.jn != nil {
		resp.Recent = cleanEvents(d.jn.Snapshot(), 25)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

// recentOrders готовит список заявок для веб-блока «Заявки и автоторговля»: новейшие
// созданные — сверху, а исполненные старше минуты скрываются из списка (лента заявок в
// памяти движка и журнале не теряется). Отсчёт минуты после исполнения идёт от
// таймстампа изменения статуса (Updated), а не создания — лимитная заявка может висеть
// «в работе» долго и исполниться позже.
// cleanEvents готовит последние n «жизненных» событий журнала для чистой ленты в UI:
// пропускает спамовые записи об ошибках отклонения заявок (код 30034 и т.п.), которые
// повторяются каждый цикл и засоряли блок «Заявки». Жизненные события — создание,
// исполнение и отмена (в т.ч. снятые застарелые и по кнопке «Очистить в работе») —
// остаются видны. Консоль и журнал journal.json фиксируют всё без фильтра.
// Возвращаются в обратном хронологическом порядке (самые новые — первыми).
func cleanEvents(j []broker.Entry, n int) []broker.Entry {
	out := make([]broker.Entry, 0, len(j))
	for _, e := range j {
		if e.Status == statusError {
			continue
		}
		out = append(out, e)
	}
	if n < len(out) {
		out = out[len(out)-n:]
	}
	// Восстановленный журнал хронологический; в ленте UI самое новое — первым.
	sort.SliceStable(out, func(i, k int) bool { return out[i].Time.After(out[k].Time) })
	return out
}

func recentOrders(orders []*PendingOrder, now time.Time) []*PendingOrder {
	sorted := make([]*PendingOrder, len(orders))
	copy(sorted, orders)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Created.After(sorted[j].Created)
	})
	cutoff := now.Add(-time.Minute)
	out := make([]*PendingOrder, 0, len(sorted))
	for _, p := range sorted {
		if p.Status == statusFilled && p.Updated.Before(cutoff) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (d *dashboard) apiModeHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Manual bool `json:"manual"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "неверный JSON", http.StatusBadRequest)
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	d.eng.SetManual(in.Manual)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (d *dashboard) apiShortHandler(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Short bool `json:"short"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "неверный JSON", http.StatusBadRequest)
		return
	}
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	d.eng.SetShort(in.Short)
	// У «бумажного» брокера шорт разрешается и в локальном портфеле, иначе pf.Sell
	// отвергнет продажу без позиции вопреки включённому переключателю.
	if d.pf != nil {
		d.pf.SetShort(in.Short)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

func (d *dashboard) apiOrderConfirmHandler(w http.ResponseWriter, r *http.Request) {
	d.handleOrderAction(w, r, false)
}

func (d *dashboard) apiOrderCancelHandler(w http.ResponseWriter, r *http.Request) {
	d.handleOrderAction(w, r, true)
}

// apiOrderClearHandler — отменяет все заявки «в работе», ещё не исполненные (кнопка
// «Очистить»). Неудачно снятые остаются в списке и вернутся в отчёте cancelled < всех.
func (d *dashboard) apiOrderClearHandler(w http.ResponseWriter, r *http.Request) {
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	n, _ := d.eng.CancelAllWorking()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(fmt.Sprintf(`{"ok":true,"cancelled":%d}`, n)))
}

func (d *dashboard) handleOrderAction(w http.ResponseWriter, r *http.Request, cancel bool) {
	if d.eng == nil {
		http.Error(w, "автоторговля выключена (запустите с --trade)", http.StatusBadRequest)
		return
	}
	var in struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.ID == "" {
		http.Error(w, "нужен id заявки", http.StatusBadRequest)
		return
	}
	var err error
	if cancel {
		err = d.eng.Cancel(in.ID)
	} else {
		err = d.eng.Confirm(d.ctx, in.ID)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"ok":true}`))
}
