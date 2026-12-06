//go:build !windows

package tray

// Controller is a no-op tray controller on non-Windows platforms.
type Controller struct{}

// New creates a no-op tray Controller.
func New(cb Callbacks) *Controller {
	return &Controller{}
}

// Start is a no-op on non-Windows platforms.
func (c *Controller) Start(initialRunning bool) {}

// SetProxyRunning is a no-op on non-Windows platforms.
func (c *Controller) SetProxyRunning(running bool) {}

// Quit is a no-op on non-Windows platforms.
func (c *Controller) Quit() {}
