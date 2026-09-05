//go:build !gui

// Заглушка графической оболочки для сборок без тега «gui» (обычный go build ./...).
// Не подключает CGO-зависимость webview; при попытке запустить --gui сообщает, как
// собрать вариант с окном. Реальная реализация — в gui.go (см. //go:build gui).
package main

import (
	"context"
	"fmt"
	"os"
)

func runGUI(_ context.Context, _ *dashboard) {
	fmt.Fprintln(os.Stderr, "графическая оболочка не включена в эту сборку: соберите с -tags gui")
	os.Exit(2)
}
