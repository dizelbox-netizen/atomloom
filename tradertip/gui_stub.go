//go:build !gui

// Заглушка графической оболочки для сборок без тега «gui» (обычный go build ./...).
// Не подключает CGO-зависимость webview; при попытке запустить --gui сообщает, как
// собрать вариант с окном. Реальная реализация — в gui.go (см. //go:build gui).
package main

import "context"

func runGUI(_ context.Context, _ *dashboard, _ func(context.Context)) error {
	return errGUIUnavailable
}
