//go:build !windows

package credential

func retryWhileInUse(operation func() error) error { return operation() }
