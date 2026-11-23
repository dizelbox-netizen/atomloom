package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/risk"
)

// engine_aibuf_test.go — тесты «буфера заявок ИИ-прогноза»: отложенные вход/выход по
// рекомендациям прогноза, ПРИВЯЗАННЫЕ К РЕКОМЕНДОВАННОМУ ВРЕМЕНИ ПРОГНОЗА (а не к цене).

// dayMSK — фиксированный тестовый торговый день (00:00 МСК).
var dayMSK = time.Date(2026, 9, 29, 0, 0, 0, 0, risk.MSK)

// atMin — момент дня по минутам-с-полуночи (например atMin(14,25) = 14:25 МСК).
func atMin(h, m int) time.Time { return dayMSK.Add(time.Duration(h*60+m) * time.Minute) }

// fcPlan строит план ИИ-прогноза с точками входа/выхода по минутам-с-полуночи
// (entryMin/exitMin, напр. 865=14:25, 900=15:00).
func fcPlan(sig string, score float64, entryMin, exitMin int) *aistrat.ForecastTradePlan {
	e := dayMSK.Add(time.Duration(entryMin) * time.Minute)
	x := dayMSK.Add(time.Duration(exitMin) * time.Minute)
	pt := func(t time.Time, p float64, kind string) aistrat.ForecastTradePoint {
		return aistrat.ForecastTradePoint{Time: t.Format(time.RFC3339), Price: p, Action: "BUY", Kind: kind}
	}
	return &aistrat.ForecastTradePlan{
		Signal: sig, Score: score, ReturnPct: 1.5,
		Entry: pt(e, 100, "entry"), Exit: pt(x, 101.5, "exit"),
		Points: []aistrat.ForecastTradePoint{pt(e, 100, "entry"), pt(x, 101.5, "exit")},
		Reason: "тестовая кругосветка",
	}
}

// feedPlan добавляет рекомендацию с будущим входом; offerEntry молчит до наступления времени
// входа, а в окне aiBufEntryWindow отдаёт BUY 13-й стратегии (дальше движок гонит его через гейты).
func TestForecastBuffer_OfferEntryByForecastTime(t *testing.T) {
	b := newForecastBuffer()
	// вход по прогнозу в 14:25 (=865), выход в 15:00 (=900)
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))

	// До времени входа (12:00 < 14:25) — буфер молчит.
	if sig, _, _, ok := b.offerEntry("SBER", atMin(12, 0)); ok {
		t.Fatalf("до времени входа предлагать нельзя, got %s", sig)
	}
	// Неизвестный тикер — молчит.
	if _, _, _, ok := b.offerEntry("GAZP", atMin(14, 25)); ok {
		t.Fatal("незнакомый тикер не должен предлагаться")
	}

	// Ровно в 14:25 (и в окне 45 мин) — предлагаем BUY с силой плана.
	sig, score, det, ok := b.offerEntry("SBER", atMin(14, 25))
	if !ok {
		t.Fatal("в окне времени входа буфер должен предлагать вход")
	}
	if sig != "BUY" || score != 0.8 {
		t.Fatalf("ожидали BUY/0.8, got %s/%.2f", sig, score)
	}
	if det == "" {
		t.Fatal("обоснование должно быть непустым")
	}

	// После окна aiBufEntryWindow сетап устарел — больше не предлагаем.
	stale := atMin(14, 25).Add(aiBufEntryWindow + time.Minute)
	if _, _, _, ok := b.offerEntry("SBER", stale); ok {
		t.Fatal("протухшая буферная заявка не должна предлагаться")
	}
}

// Позиция по тикеру уже открыта — вход по буферной заявке не предлагаем (защита от двойного).
func TestForecastBuffer_OfferEntrySuppressedWhenHeld(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))

	b.setHeld(map[string]int{"SBER": 100}) // позиция есть
	if _, _, _, ok := b.offerEntry("SBER", atMin(14, 25)); ok {
		t.Fatal("при открытой позиции вход не предлагается")
	}
	b.setHeld(map[string]int{"SBER": 0}) // позиции нет
	if _, _, _, ok := b.offerEntry("SBER", atMin(14, 25)); !ok {
		t.Fatal("при пустой позиции вход предлагается")
	}
}

// Продажа — тоже отложенная заявка: выход по времени прогноза (ExitAt) даёт сигнальный вывод
// (продажа лонга / покрытие шорта), который уходит под наблюдение слоя исполнения.
func TestForecastBuffer_ExitActionsByForecastTime(t *testing.T) {
	// Лонг: вход 14:25, выход 15:00. В 14:00 позиция есть, время выхода ещё не пришло — тихо.
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))
	b.setHeld(map[string]int{"SBER": 1})
	if ex := b.exitActions(atMin(14, 0), nil, nil); len(ex) != 0 {
		t.Fatalf("до времени выхода выходов нет, got %d", len(ex))
	}
	// В 15:00 — продажа лонга по времени прогноза (без фиксации цены → прайс 0, живая цена).
	ex := b.exitActions(atMin(15, 0), nil, nil)
	if len(ex) != 1 {
		t.Fatalf("ожидали 1 выход, got %d", len(ex))
	}
	a := ex[0]
	if a.IsBuy || a.Shares != 1 || a.Price != 0 {
		t.Fatalf("ожидали продажу 1 шт без фиксации цены, got %+v", a)
	}
	if a.Reason == "" || a.Reason[:len("сигнал продажи")] != "сигнал продажи" {
		t.Fatalf("reason не похож на сигнальный выход: %q", a.Reason)
	}

	// Позиции нет — выход не создаётся.
	b.setHeld(map[string]int{"SBER": 0})
	if ex := b.exitActions(atMin(15, 0), nil, nil); len(ex) != 0 {
		t.Fatalf("при отсутствии позиции выхода нет, got %d", len(ex))
	}

	// Шорт: цепочка SELL, выход — покрытие шорта покупкой.
	bs := newForecastBuffer()
	bs.feedPlan("GAZP", fcPlan("SELL", 0.7, 865, 900), atMin(12, 0))
	bs.setHeld(map[string]int{"GAZP": -5})
	exs := bs.exitActions(atMin(15, 0), nil, nil)
	if len(exs) != 1 || !exs[0].IsBuy || !exs[0].Short || exs[0].Shares != 5 {
		t.Fatalf("ожидали покрытие шорта 5 шт, got %+v", exs)
	}
}

// snapshot — список буферных заявок для веб-блока: время входа/выхода в HH:MM и корректная
// стадия («ожидает времени входа», «в позиции — ожидание выхода», «выход активен»).
func TestForecastBuffer_Snapshot(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0)) // вход 14:25, выход 15:00

	// До времени входа — ждём; времени выхода нет.
	ss := b.snapshot(atMin(13, 0))
	if len(ss) != 1 || ss[0].Ticker != "SBER" {
		t.Fatalf("ожидали 1 буферную заявку, got %+v", ss)
	}
	if ss[0].EntryTime != "14:25" || ss[0].ExitTime != "15:00" || ss[0].Signal != "BUY" {
		t.Fatalf("неверные времена/сигнал снапшота: %+v", ss[0])
	}
	if ss[0].Status != "ожидает времени входа «ИИ-прогноза»" {
		t.Fatalf("статус до входа: %q", ss[0].Status)
	}

	// Вошли в позицию — ждём выхода по прогнозу.
	b.setHeld(map[string]int{"SBER": 100})
	ss2 := b.snapshot(atMin(14, 30))
	if ss2[0].Status != "в позиции — ожидание выхода по прогнозу" {
		t.Fatalf("статус в позиции: %q", ss2[0].Status)
	}

	// Время выхода наступило — выход активен (в наблюдении).
	ss3 := b.snapshot(atMin(15, 1))
	if ss3[0].Status != "выход по прогнозу активен — в наблюдении" {
		t.Fatalf("статус выхода: %q", ss3[0].Status)
	}

	// Пустой буфер — nil.
	if b2 := newForecastBuffer(); b2.snapshot(atMin(13, 0)) != nil {
		t.Fatal("пустой буфер должен давать nil-снапшот")
	}
}

// HOLD или уже прошедший вход — буферная заявка по тикеру снимается.
func TestForecastBuffer_FeedClearsOnHoldOrPastEntry(t *testing.T) {
	b := newForecastBuffer()
	inWindow := atMin(14, 26) // через минуту после входа 14:25 — в окне

	// Сначала заявка с будущим входом существует.
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))
	if _, _, _, ok := b.offerEntry("SBER", inWindow); !ok {
		t.Fatal("заявка должна существовать до замены")
	}
	// HOLD — заявка снимается.
	b.feedPlan("SBER", &aistrat.ForecastTradePlan{Signal: "HOLD"}, inWindow)
	if _, _, _, ok := b.offerEntry("SBER", inWindow); ok {
		t.Fatal("после HOLD буферная заявка снята")
	}
	// Кладём снова и тут же «кормим» планом, чей вход (14:25) уже НЕ в будущем
	// (now=16:00 после входа) — заявка тоже снимается.
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(16, 0))
	if _, _, _, ok := b.offerEntry("SBER", inWindow); ok {
		t.Fatal("вход уже прошёл — заявка снята")
	}
}

// Буферные заявки переживают рестарт: задачи и троттлинг сохраняются на диск (save) и
// восстанавливаются в новом буфере (restore) без потери будущего входа/выхода.
func TestForecastBuffer_PersistAcrossRestart(t *testing.T) {
	path := t.TempDir() + "/aibuf.json"

	// Сессия 1: наполняем буфер будущим входом и сохраняем.
	b1 := newForecastBuffer()
	b1.SetStatePath(path)
	b1.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0)) // вход 14:25, выход 15:00
	b1.feedPlan("GAZP", fcPlan("SELL", 0.6, 900, 950), atMin(12, 0))
	b1.save()

	// Сессия 2 (после «рестарта»): новый буфер с тем же путём, восстанавливаем.
	b2 := newForecastBuffer()
	b2.SetStatePath(path)
	b2.restore()

	if len(b2.tasks) != 2 {
		t.Fatalf("после рестарта ожидали 2 буферные заявки, получили %d", len(b2.tasks))
	}
	// SBER: вход по прогнозу всё ещё в будущем — в окне предлагается, сила плана сохранена.
	sig, score, _, ok := b2.offerEntry("SBER", atMin(14, 25))
	if !ok || sig != "BUY" || score != 0.8 {
		t.Fatalf("после рестарта в окне входа предлагать BUY/0.8, got %s/%.2f/%v", sig, score, ok)
	}
	// GAZP — цепочка на шорт (SELL): выход по прогнозу в 15:50; после него при открытой
	// позиции даёт покрытие шорта.
	b2.setHeld(map[string]int{"GAZP": -10})
	ex := b2.exitActions(atMin(16, 0), nil, nil)
	found := false
	for _, a := range ex {
		if a.Ticker == "GAZP" && a.IsBuy && a.Short {
			found = true
		}
	}
	if !found {
		t.Fatalf("после рестарта ожидали буферное покрытие шорта GAZP, получили %+v", ex)
	}
}

// Повреждённый файл буфера не роняет восстановление (необработанная запись пропускается).
func TestForecastBuffer_RestoreIgnoresBadEntries(t *testing.T) {
	path := t.TempDir() + "/aibuf.json"
	if err := writeJSONAtomic(path, map[string]interface{}{
		"tasks": map[string]interface{}{
			"SBER": map[string]interface{}{"ticker": "SBER", "signal": "BUY", "entryAt": atMin(14, 25)}, // нет сигнала EntryAt? есть
			"BAD":  map[string]interface{}{"ticker": "BAD", "signal": "", "entryAt": atMin(14, 25)},     // пустой сигнал — мусор
		},
	}); err != nil {
		t.Fatal(err)
	}
	b := newForecastBuffer()
	b.SetStatePath(path)
	b.restore() // не должен упасть
	if _, ok := b.tasks["BAD"]; ok {
		t.Fatal("запись с пустым сигналом не должна восстанавливаться")
	}
}

// Сортировка снапшота буфера: заявки, уже находящиеся в наблюдении (время входа наступило
// и она в окне входа/гейтов), идут В НАЧАЛЕ списка; отложенные (ждут времени входа) — позже
// и помечаются Deferred для зелёной подсветки в интерфейсе.
func TestForecastBuffer_SnapshotOrdersObservingFirst(t *testing.T) {
	b := newForecastBuffer()
	// feedPlan создаёт задачу, только если время входа в БУДУЩЕМ; вызываем все при 09:00.
	// ZZZ — отложенная (вход 15:00, сейчас ~10:10).
	b.feedPlan("ZZZ", fcPlan("BUY", 0.8, 900, 960), atMin(9, 0))
	// AAA — время входа 10:00 уже наступило: к 10:10 она в окне входа и идёт через наблюдение.
	b.feedPlan("AAA", fcPlan("BUY", 0.8, 600, 700), atMin(9, 0))
	// MMM — тоже отложенная (вход 15:20), чтобы исключить ложный алфавитный порядок.
	b.feedPlan("MMM", fcPlan("BUY", 0.8, 920, 980), atMin(9, 0))

	// now=10:10: AAA в окне входа (10:00..10:45) — в наблюдении; ZZZ/MMM время ещё впереди.
	got := b.snapshot(atMin(10, 10))
	if len(got) != 3 {
		t.Fatalf("ожидали 3 буферные заявки, получили %d", len(got))
	}
	if got[0].Ticker != "AAA" || !got[0].Observing {
		t.Fatalf("заявка в наблюдении должна быть первой, got %s observing=%v", got[0].Ticker, got[0].Observing)
	}
	for _, o := range got[1:] {
		if o.Observing {
			t.Fatalf("после первой наблюдаемой не должно быть наблюдаемых, got %s", o.Ticker)
		}
		if !o.Deferred {
			t.Fatalf("отложенная заявка %s должна быть Deferred", o.Ticker)
		}
	}
	if got[1].Ticker != "MMM" || got[2].Ticker != "ZZZ" {
		t.Fatalf("отложенные должны идти по алфавиту, got %s, %s", got[1].Ticker, got[2].Ticker)
	}

	// now=15:05: вход ZZZ (15:00) наступил и она в окне — поднимается первой; MMM всё ещё
	// отложена (вход 15:20), AAA к этому моменту окно входа уже истекло (→ не наблюдается).
	got2 := b.snapshot(atMin(15, 5))
	if got2[0].Ticker != "ZZZ" || !got2[0].Observing {
		t.Fatalf("после наступления времени входа ZZZ должна стать первой, got %s observing=%v", got2[0].Ticker, got2[0].Observing)
	}
	// Среди не-наблюдаемых — алфавитный порядок: AAA (сетап устарел, без флагов) раньше MMM.
	if got2[1].Ticker != "AAA" || got2[1].Observing || got2[1].Deferred {
		t.Fatalf("AAA с истёкшим окном — без флагов после наблюдаемых, got %s obs=%v def=%v", got2[1].Ticker, got2[1].Observing, got2[1].Deferred)
	}
	if got2[2].Ticker != "MMM" || !got2[2].Deferred {
		t.Fatalf("MMM должна оставаться отложенной последней, got %s deferred=%v", got2[2].Ticker, got2[2].Deferred)
	}
}

// Прогрев после рестарта: пока модель ИИ не дала ответа (plan == nil), НЕ стираем
// восстановленную задачу — иначе первый же цикл снёс бы «пережившие рестарт» заявки,
// а через пару минут буфер наполнился бы заново (окно «пустого» буфера на старте).
func TestForecastBuffer_FeedPlanNilDoesNotErase(t *testing.T) {
	b := newForecastBuffer()
	// Восстановленная задача: отложенный вход 14:25, создана «до рестарта».
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))
	if _, ok := b.tasks["SBER"]; !ok {
		t.Fatal("задача SBER должна существовать")
	}

	// Модель ещё не прогрелась → план nil. Задача должна СОХРАНИТЬСЯ (пережить прогрев).
	b.feedPlan("SBER", nil, atMin(13, 0))
	if _, ok := b.tasks["SBER"]; !ok {
		t.Fatal("при плане nil (прогрев) восстановленная задача не должна стираться")
	}

	// Модель готова и уверенно говорит HOLD (прибыльного сетапа нет) → задачу снимаем.
	b.feedPlan("SBER", &aistrat.ForecastTradePlan{Signal: "HOLD"}, atMin(13, 5))
	if _, ok := b.tasks["SBER"]; ok {
		t.Fatal("при явном HOLD задачи быть не должно")
	}
}

// TestForecastBuffer_ExitSkipsLoss — выход по расписанию прогноза — рекомендация, а не
// призыв к действию: из позиции в УБЫТКЕ по прогнозному времени не выходим (02.10:
// LSNG/VKCO, буферные выходы 17:05/17:10 зафиксировали по −0.3% в плоском дне). Убыток
// ведёт обычная механика (стоп/жёсткий рез). Задача не снимается: при возврате цены выше
// средней входа выход исполняется — в прибыль. Шорт — зеркально.
func TestForecastBuffer_ExitSkipsLoss(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", 0.8, 865, 900), atMin(12, 0))
	b.setHeld(map[string]int{"SBER": 10})
	prices := map[string]float64{"SBER": 99.5}
	avgs := map[string]float64{"SBER": 100.0}
	if ex := b.exitActions(atMin(15, 0), prices, avgs); len(ex) != 0 {
		t.Fatalf("в убытке (99.5 < 100) выход по расписанию не должен продаваться, got %+v", ex)
	}
	// Цена вернулась выше средней входа — выход исполняется (в прибыль).
	prices["SBER"] = 100.2
	ex := b.exitActions(atMin(15, 0), prices, avgs)
	if len(ex) != 1 || ex[0].IsBuy || ex[0].Shares != 10 {
		t.Fatalf("в прибыли (100.2 ≥ 100) выход должен исполниться, got %+v", ex)
	}
	// Нет цены/средней (карта пустая) — прежнее поведение: выход по времени.
	if ex := b.exitActions(atMin(15, 0), nil, nil); len(ex) != 1 {
		t.Fatalf("без цен/средних — прежнее поведение, got %d", len(ex))
	}

	// Шорт в убытке (цена выше средней входа) — по расписанию не покрываем.
	bs := newForecastBuffer()
	bs.feedPlan("GAZP", fcPlan("SELL", 0.7, 865, 900), atMin(12, 0))
	bs.setHeld(map[string]int{"GAZP": -5})
	ps := map[string]float64{"GAZP": 101.0}
	as := map[string]float64{"GAZP": 100.0}
	if exs := bs.exitActions(atMin(15, 0), ps, as); len(exs) != 0 {
		t.Fatalf("шорт в убытке (101 > 100) не должен покрываться по расписанию, got %+v", exs)
	}
	// Шорт в прибыли (цена ниже входа) — покрывается.
	ps["GAZP"] = 99.0
	if exs := bs.exitActions(atMin(15, 0), ps, as); len(exs) != 1 || !exs[0].IsBuy || !exs[0].Short {
		t.Fatalf("шорт в прибыли должен покрываться, got %+v", exs)
	}
}

// TestForecastBuffer_SourcePriority — буферные заявки двух источников («ai» — жёлтая
// «ИИ-прогноз», «ai2» — python-ансамбль): заявка на тикер одна; свой источник обновляет
// свою задачу безусловно, чужой вытесняет только более сильным сетапом (score);
// HOLD/просрочка снимает заявку только СВОЕГО источника.
func TestForecastBuffer_SourcePriority(t *testing.T) {
	b := newForecastBuffer()
	ai := fcPlan("BUY", 0.5, 12*60+0, 15*60)   // жёлтая: вход 12:00, score 0.5
	ai2 := fcPlan("BUY", 0.9, 12*60+30, 16*60) // ИИ2: вход 12:30, score 0.9
	now := atMin(10, 0)

	b.feedPlan("SBER", ai, now)
	b.feedPlanSrc("SBER", ai2, now, "ai2")
	if task := b.tasks["SBER"]; task == nil || task.Source != "ai2" {
		t.Fatalf("ИИ2 с более сильным сетапом должен вытеснить жёлтый, got %+v", task)
	}

	// Слабый жёлтый план не вытесняет сильный ИИ2.
	b.feedPlan("SBER", fcPlan("BUY", 0.4, 13*60, 17*60), now)
	if task := b.tasks["SBER"]; task == nil || task.Source != "ai2" {
		t.Fatalf("слабый жёлтый план должен проиграть ИИ2, got %+v", task)
	}
	// Сильный жёлтый вытесняет ИИ2.
	b.feedPlan("SBER", fcPlan("BUY", 0.95, 13*60, 17*60), now)
	if task := b.tasks["SBER"]; task == nil || task.Source != "ai" {
		t.Fatalf("сильный жёлтый план должен вытеснить ИИ2, got %+v", task)
	}

	// HOLD жёлтой НЕ стирает заявку ИИ2.
	b2 := newForecastBuffer()
	b2.feedPlanSrc("GAZP", fcPlan("BUY", 0.8, 12*60, 15*60), now, "ai2")
	b2.feedPlan("GAZP", &aistrat.ForecastTradePlan{Signal: "HOLD"}, now)
	if task := b2.tasks["GAZP"]; task == nil || task.Source != "ai2" {
		t.Fatalf("HOLD жёлтой не должен снимать заявку ИИ2, got %+v", task)
	}
	// HOLD ИИ2 снимает её собственную.
	b2.feedPlanSrc("GAZP", &aistrat.ForecastTradePlan{Signal: "HOLD"}, now, "ai2")
	if task := b2.tasks["GAZP"]; task != nil {
		t.Fatalf("HOLD своего источника должен снять заявку, got %+v", task)
	}
}

// TestForecastBuffer_RefreshAI2BuildsPlan — refreshAI2 строит буферную заявку из пути
// ИИ2: исходный путь сохраняет свои цены и время; задача помечается source="ai2".
func TestForecastBuffer_RefreshAI2BuildsPlan(t *testing.T) {
	b := newForecastBuffer()
	// Путь ИИ2 от 10:00 с dips/пиками: 100 → дно 99 → пик 101.
	now := atMin(10, 5)
	fc := []AI2Point{}
	for i, p := range []float64{100, 100, 99, 99.3, 100.2, 100.8, 101, 100.6} {
		fc = append(fc, AI2Point{Time: atMin(10, 0).Add(time.Duration(i*15) * time.Minute), Price: p})
	}
	a := signedAI2RecordsFixture(t, map[string]AI2Rec{"SBER": {Forecast: fc, SchemaVersion: "causal-v2", ValidationStatus: "complete", ExecutionApproval: "approved", AsOf: now.Add(-time.Minute), ValidUntil: now.Add(20 * time.Minute), Confidence: .9, MetaPass: true}}, now)
	b.refreshAI2(a, "SBER", 100, now)
	tk := b.tasks["SBER"]
	if tk == nil || tk.Source != "ai2" {
		t.Fatalf("ожидали буферную заявку ИИ2, got %+v", tk)
	}
	if tk.Signal != "BUY" {
		t.Fatalf("ожидали BUY из свинг-плана пути, got %s", tk.Signal)
	}
	// The scheduled entry must match an original forecast timestamp.
	if !tk.EntryAt.After(now) {
		t.Fatalf("entry must still be in the future, got %v", tk.EntryAt)
	}
	found := false
	for _, p := range fc {
		if tk.EntryAt.Equal(p.Time) {
			found = true
		}
	}
	if !found {
		t.Fatal("entry time was rebased", tk.EntryAt)
	}
	if _, _, _, ok := b.offerEntry("SBER", now.Add(31*time.Minute)); ok {
		t.Fatal("buffer revived expired forecast")
	}
	// A revoked forecast must clear the task even during the refresh throttle.
	rec := *a.RecommendationByTicker("SBER")
	rec.ExecutionApproval = "research_only"
	raw, err := json.Marshal(ai2File{Tickers: map[string]AI2Rec{"SBER": rec}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	b.refreshAI2(a, "SBER", 100, now.Add(time.Second))
	if b.tasks["SBER"] != nil {
		t.Fatal("throttle retained unapproved plan")
	}

}

// TestForecastBuffer_PersistSource — источник заявки переживает рестарт (save/restore).
func TestForecastBuffer_PersistSource(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/buf.json"
	b := newForecastBuffer()
	b.SetStatePath(path)
	b.feedPlanSrc("SBER", fcPlan("BUY", 0.8, 12*60, 15*60), atMin(10, 0), "ai2")
	b.save()

	b2 := newForecastBuffer()
	b2.SetStatePath(path)
	b2.restore()
	if task := b2.tasks["SBER"]; task == nil || task.Source != "ai2" {
		t.Fatalf("после рестарта источник должен сохраниться ai2, got %+v", task)
	}
}
