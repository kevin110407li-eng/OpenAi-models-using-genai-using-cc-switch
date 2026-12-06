package tray

const (
	TooltipTitle = "GenAI → OpenAI Proxy"
)

// Callbacks connects system tray menu actions back to the desktop application.
type Callbacks struct {
	OnShowWindow  func()
	OnToggleProxy func()
	OnQuit        func()
}

func toggleMenuLabel(running bool) string {
	if running {
		return "Stop Proxy"
	}
	return "Start Proxy"
}

func tooltipText(running bool) string {
	if running {
		return TooltipTitle + " (Running)"
	}
	return TooltipTitle + " (Stopped)"
}
