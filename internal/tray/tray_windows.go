//go:build windows

package tray

import (
	"runtime"
	"sync"
	"sync/atomic"

	"fyne.io/systray"
)

// Controller manages the Windows system tray icon and menu lifecycle on its
// own dedicated OS thread so it never blocks or deadlocks the Wails UI thread.
type Controller struct {
	cb Callbacks

	startOnce sync.Once
	quitOnce  sync.Once
	doneOnce  sync.Once

	started atomic.Bool
	exited  atomic.Bool
	running atomic.Bool

	done chan struct{}

	mu      sync.Mutex
	mToggle *systray.MenuItem
}

// New creates a new tray Controller with the supplied callbacks.
func New(cb Callbacks) *Controller {
	return &Controller{
		cb:   cb,
		done: make(chan struct{}),
	}
}

// Start launches the Win32 system tray icon and message loop on a dedicated
// locked OS thread. It is non-blocking and safe to call from Wails OnStartup.
func (c *Controller) Start(initialRunning bool) {
	c.running.Store(initialRunning)
	c.startOnce.Do(func() {
		c.started.Store(true)
		go func() {
			// Win32 window creation and GetMessageW must execute on the same OS
			// thread, isolated from Wails's main WebView2 UI thread.
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			systray.Run(c.onReady, c.onExit)
		}()
	})
}

// SetProxyRunning updates the tray menu toggle label and hover tooltip to
// reflect the current proxy server state.
func (c *Controller) SetProxyRunning(running bool) {
	c.running.Store(running)

	c.mu.Lock()
	item := c.mToggle
	c.mu.Unlock()

	if item != nil && !c.exited.Load() {
		item.SetTitle(toggleMenuLabel(running))
		systray.SetTooltip(tooltipText(running))
	}
}

// Quit removes the tray icon and exits the tray message loop cleanly.
func (c *Controller) Quit() {
	c.quitOnce.Do(func() {
		if c.started.Load() {
			systray.Quit()
		}
		c.closeDone()
	})
}

func (c *Controller) onReady() {
	systray.SetIcon(trayIconICO())
	systray.SetTooltip(tooltipText(c.running.Load()))

	systray.SetOnTapped(func() {
		if c.cb.OnShowWindow != nil {
			go c.cb.OnShowWindow()
		}
	})

	mShow := systray.AddMenuItem("Show Window", "Show and focus the application window")
	mToggle := systray.AddMenuItem(toggleMenuLabel(c.running.Load()), "Start or stop the local proxy")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Quit", "Stop the proxy and quit")

	c.mu.Lock()
	c.mToggle = mToggle
	running := c.running.Load()
	c.mu.Unlock()

	// Sync once more in case SetProxyRunning was called before onReady completed.
	mToggle.SetTitle(toggleMenuLabel(running))
	systray.SetTooltip(tooltipText(running))

	go func() {
		for {
			select {
			case <-c.done:
				return
			case _, ok := <-mShow.ClickedCh:
				if !ok {
					return
				}
				if c.cb.OnShowWindow != nil {
					go c.cb.OnShowWindow()
				}
			case _, ok := <-mToggle.ClickedCh:
				if !ok {
					return
				}
				if c.cb.OnToggleProxy != nil {
					go c.cb.OnToggleProxy()
				}
			case _, ok := <-mQuit.ClickedCh:
				if !ok {
					return
				}
				if c.cb.OnQuit != nil {
					go c.cb.OnQuit()
				}
			}
		}
	}()
}

func (c *Controller) onExit() {
	c.exited.Store(true)
	c.closeDone()
}

func (c *Controller) closeDone() {
	c.doneOnce.Do(func() {
		close(c.done)
	})
}
