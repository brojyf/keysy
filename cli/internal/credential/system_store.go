package credential

import (
	"fmt"
	"time"
)

const (
	systemStoreNoticeDelay = 3 * time.Second
	systemStoreTimeout     = time.Minute
)

var ErrNoAnswer = fmt.Errorf("no answer in %.0f seconds", systemStoreTimeout.Seconds())

func (s Store) waitForSystemStore(operation func() error) error {
	if s.NoAnswer {
		return ErrNoAnswer
	}
	done := make(chan error, 1)
	go func() { done <- operation() }()
	notice, timeout := time.After(systemStoreNoticeDelay), time.After(systemStoreTimeout)
	for {
		select {
		case err := <-done:
			return err
		case <-notice:
			fmt.Fprintln(s.Stderr, "Waiting for the system credential store. Unlock it if it asks you to.")
		case <-timeout:
			return ErrNoAnswer
		}
	}
}
