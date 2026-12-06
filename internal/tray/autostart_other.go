//go:build !windows

package tray

// SetAutoStart is a no-op on non-Windows platforms.
func SetAutoStart(enabled bool) error {
	return nil
}

// IsAutoStartEnabled returns false on non-Windows platforms.
func IsAutoStartEnabled() (bool, error) {
	return false, nil
}
