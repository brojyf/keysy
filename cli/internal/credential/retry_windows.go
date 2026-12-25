package credential

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

// https://go.dev/issue/32188
func retryWhileInUse(operation func() error) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := operation()
		inUse := errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
		if !inUse || time.Now().After(deadline) {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
}
