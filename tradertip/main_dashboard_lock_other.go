//go:build !unix

package main

import "fmt"

func retainDashboardAccountLock(fd int) error {
	if fd != 0 {
		return fmt.Errorf("запуск с дескриптором блокировки счёта доступен на Unix")
	}
	return nil
}
