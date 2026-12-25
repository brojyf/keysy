package credential

import (
	"bytes"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestWaitForSystemStore(t *testing.T) {
	const notice = "Waiting for the system credential store. Unlock it if it asks you to.\n"
	for _, test := range []struct {
		name   string
		delay  time.Duration
		want   error
		stderr string
	}{
		{"fast answer", systemStoreNoticeDelay / 2, errNoKeyring, ""},
		{"slow answer", systemStoreTimeout / 2, errNoKeyring, notice},
		{"no answer", systemStoreTimeout * 2, ErrNoAnswer, notice},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var stderr bytes.Buffer
				err := Store{Stderr: &stderr}.waitForSystemStore(func() error { time.Sleep(test.delay); return errNoKeyring })
				time.Sleep(test.delay)
				if !errors.Is(err, test.want) || stderr.String() != test.stderr {
					t.Errorf("waitForSystemStore = %v, stderr %q; want %v, %q", err, stderr.String(), test.want, test.stderr)
				}
			})
		})
	}
}
