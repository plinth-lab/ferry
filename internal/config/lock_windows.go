//go:build windows

package config

func acquireFileLock(_ string) (func(), error) {
	return func() {}, nil
}
