//go:build windows

package tray

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	appValueName = "GenAIOpenAIProxy"
)

// SetAutoStart enables or disables launching the application on Windows sign-in.
func SetAutoStart(enabled bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open registry Run key: %w", err)
	}
	defer key.Close()

	if enabled {
		exePath, err := os.Executable()
		if err != nil {
			return fmt.Errorf("resolve executable path: %w", err)
		}
		quoted := fmt.Sprintf(`"%s"`, exePath)
		if err := key.SetStringValue(appValueName, quoted); err != nil {
			return fmt.Errorf("set registry Run value: %w", err)
		}
		return nil
	}

	err = key.DeleteValue(appValueName)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf("delete registry Run value: %w", err)
	}
	return nil
}

// IsAutoStartEnabled reports whether the application is registered to start with Windows.
func IsAutoStartEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("open registry Run key: %w", err)
	}
	defer key.Close()

	val, _, err := key.GetStringValue(appValueName)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read registry Run value: %w", err)
	}
	return strings.TrimSpace(val) != "", nil
}
