package broker

import (
	"context"
	pb "github.com/russianinvestments/invest-api-go-sdk/proto"
	"reflect"
	"testing"
	"time"
)

func TestVolumeContractTinkoffDeclaresLots(t *testing.T) {
	at := time.Date(2020, 1, 2, 10, 0, 0, 0, time.UTC)
	b := contractCandleBroker(t, []*pb.HistoricCandle{contractCandle(at)})
	rows, err := b.Candles(context.Background(), "A", 1, at, at.Add(time.Hour))
	if err != nil || len(rows) != 1 || rows[0].Volume != 7 || reflect.ValueOf(rows[0]).FieldByName("VolumeUnit").String() != "lots" {
		t.Fatal("SDK lot units lost at candle boundary", rows, err)
	}
}
