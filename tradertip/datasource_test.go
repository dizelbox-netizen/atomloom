package main

import (
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/moex"
)

// fakeBroker — простейшая заглушка интерфейса broker.Broker (не Tinkoff),
// чтобы проверить ветку resolveDataSource «не т-инвестиции».
type fakePlainBroker struct{}

func (fakePlainBroker) Name() string                                           { return "paper" }
func (fakePlainBroker) Accounts() ([]broker.Account, error)                    { return nil, nil }
func (fakePlainBroker) Positions() ([]broker.Position, error)                  { return nil, nil }
func (fakePlainBroker) Balance() (float64, error)                              { return 0, nil }
func (fakePlainBroker) Buy(t string, n int, l float64) (*broker.Order, error)  { return nil, nil }
func (fakePlainBroker) Sell(t string, n int, l float64) (*broker.Order, error) { return nil, nil }
func (fakePlainBroker) OrderStatus(id string) (string, error)                  { return "", nil }
func (fakePlainBroker) CancelOrder(id string) error                            { return nil }
func (fakePlainBroker) WorkingOrders() ([]broker.Order, error)                 { return nil, nil }
func (fakePlainBroker) Lot(t string) int                                       { return 1 }
func (fakePlainBroker) Quote(t string) (broker.Quote, error)                   { return broker.Quote{}, nil }

// resolveDataSource: явные режимы и режим auto по умолчанию.
func TestResolveDataSource(t *testing.T) {
	fallback := moex.New(5 * time.Second)
	// Нулевое значение Tinkoff (боевой счёт, sandbox false) — для проверки ветки
	// «Т-Инвестиции на реальном счёте» без обращения к сети.
	tk := &broker.Tinkoff{}

	cases := []struct {
		name   string
		mode   string
		br     broker.Broker
		want   broker.Broker // nil — ожидаем MOEX (fallback)
		nilSrc bool
	}{
		{"явный moex без брокера", "moex", nil, nil, false},
		{"явный moex с тинькофф", "moex", tk, nil, false},
		{"явный tinkoff без брокера", "tinkoff", nil, nil, true},
		{"явный tinkoff с брокером", "tinkoff", tk, tk, false},
		{"auto без брокера", "auto", nil, nil, false},
		{"auto c бумажным брокером", "auto", fakePlainBroker{}, nil, false},
		{"auto c реальным тинькофф", "auto", tk, tk, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src, _ := resolveDataSource(c.mode, c.br, fallback, "")
			if c.nilSrc {
				if src != nil {
					t.Fatalf("ожидали nil источник, получили %T", src)
				}
				return
			}
			if src == nil {
				t.Fatalf("ожидали источник, получили nil")
			}
			if c.want == nil {
				if _, ok := src.(*moex.Client); !ok {
					t.Fatalf("ожидали MOEX, получили %T", src)
				}
				return
			}
			if src != tk {
				t.Fatalf("ожидали брокер Т-Инвестиций, получили %T", src)
			}
		})
	}
}
