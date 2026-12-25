package credential

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestWaitForSystemStore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if err := waitForSystemStore(func() error { time.Sleep(systemStoreTimeout / 2); return errNoKeyring }); !errors.Is(err, errNoKeyring) {
			t.Errorf("slow answer = %v, want the store's answer", err)
		}
		answered := make(chan struct{})
		defer close(answered)
		if err := waitForSystemStore(func() error { <-answered; return nil }); err == nil || err.Error() != "no answer in 60 seconds" {
			t.Errorf("no answer = %v, want a timeout", err)
		}
	})
}
