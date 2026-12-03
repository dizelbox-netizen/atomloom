package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/portfoliorelease"
	"tradertip/internal/reconciliation"
	"tradertip/internal/researchstore"
	"tradertip/internal/strictjson"
)

type entryReceiptReader interface {
	ReadSandboxEntryReceipt(context.Context, string, string) (broker.EvidenceDocument, bool, error)
}

func captureEntryOrders(ctx context.Context, reader entryReceiptReader, ledger reconciliation.Export, history []submissionHistoryRecord) ([]byte, error) {
	from, until := ledger.Opening.At, ledger.Closing.At
	orders := make(map[string]bool)
	var accepted []submissionHistoryRecord
	account := portfoliorelease.PortfolioAccountID(ledger.Account)
	for _, row := range history {
		intent, done := row.Intent, row.Completion
		if !intent.At.IsZero() && !intent.At.Before(until) ||
			done != nil && !done.At.IsZero() && done.At.Before(from) ||
			intent.Request != nil && !intent.Request.IsBuy {
			continue
		}
		if intent.Request == nil || !intent.BrokerBound || intent.AccountSHA256 != account || done == nil {
			return nil, fmt.Errorf("у покупки из журнала нет подтверждённой привязки к счёту или завершения")
		}
		id := done.BrokerOrderID
		if id == "" {
			continue
		}
		if orders[id] {
			return nil, fmt.Errorf("две записи отправки ссылаются на одну заявку брокера")
		}
		orders[id] = true
		accepted = append(accepted, row)
	}
	docs := make([]broker.EvidenceDocument, 0, len(accepted))
	size := 0
	for _, row := range accepted {
		doc, admitted, err := reader.ReadSandboxEntryReceipt(ctx, row.Completion.BrokerOrderID, row.Intent.ID)
		if err != nil {
			return nil, err
		}
		if admitted {
			size += len(doc.Request) + len(doc.Response)
			if size > portfoliorelease.PortfolioEvaluationMaxBytes {
				return nil, fmt.Errorf("архив покупок превышает размер финансового отчёта")
			}
			docs = append(docs, doc)
		}
	}
	raw, err := json.Marshal(docs)
	if err != nil {
		return nil, err
	}
	draft := portfoliorelease.PortfolioEvaluation{Schema: portfoliorelease.PortfolioEvaluationSchema, Ledger: ledger}
	if err := draft.AttachEntryOrders(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func runCollectEntryOrders(ctx context.Context, args []string, out, diagnostic io.Writer) error {
	flags := flag.NewFlagSet("collect-entry-orders", flag.ContinueOnError)
	flags.SetOutput(diagnostic)
	ledgerPath := flags.String("ledger", "", "сверенный денежный журнал Sandbox")
	submissions := flags.String("submissions", "", "журнал отправки *.submissions.jsonl")
	output := flags.String("output", "", "новый файл архива заявок")
	tokenFile := flags.String("token-file", "", "файл токена Sandbox")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *ledgerPath == "" || *submissions == "" || *output == "" || *tokenFile == "" {
		return fmt.Errorf("для сбора нужны --ledger, --submissions, --output и --token-file")
	}
	ledgerRaw, err := researchstore.ReadFile(*ledgerPath, portfoliorelease.PortfolioEvaluationMaxBytes)
	if err != nil {
		return err
	}
	var ledger reconciliation.Export
	if strictjson.Check(ledgerRaw) != nil || json.Unmarshal(ledgerRaw, &ledger) != nil {
		return fmt.Errorf("неверный формат денежного журнала")
	}
	report, err := reconciliation.Check(ledger)
	if err != nil || report.Status != "EXPORT_CONSISTENT" || ledger.Closing.At.After(time.Now()) {
		return fmt.Errorf("нужен сверенный денежный журнал за завершённый период")
	}
	raw, err := readEngineCheckpoint(*submissions)
	if err != nil {
		return err
	}
	history, err := parseSubmissionHistory(raw)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	client, err := broker.NewSandboxEvidenceClient(ctx, broker.EvidenceConfig{
		Token: readTokenFile(*tokenFile), AccountID: ledger.Account, RPS: 5,
	})
	if err != nil {
		return err
	}
	archive, readErr := captureEntryOrders(ctx, client, ledger, history)
	closeErr := client.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return fmt.Errorf("не удалось завершить подключение к Sandbox")
	}
	if err := researchstore.WriteNew(*output, archive); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Сохранён архив состояний покупок из журнала отправки.")
	return err
}
