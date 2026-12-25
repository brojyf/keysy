package credential

import (
	"fmt"
	"time"
)

const systemStoreTimeout = time.Minute

func waitForSystemStore(operation func() error) error {
	done := make(chan error, 1)
	go func() { done <- operation() }()
	select {
	case err := <-done:
		return err
	case <-time.After(systemStoreTimeout):
		return fmt.Errorf("no answer in %.0f seconds", systemStoreTimeout.Seconds())
	}
}
