// shell/windows/placement.go

package windows

import "github.com/wailsapp/wails/v3/pkg/application"

type Geometry struct {
	X, Y, Width, Height int
	Maximised           bool
	Monitor             string
}

// PlaceWindow moves win to a saved rectangle, clamped to the monitors present, and returns where it put it; call it
// only once the GUI runs.
func PlaceWindow(win *application.WebviewWindow, geometry *Geometry, minWidth, minHeight int) *Geometry {
	placed := fit(geometry, application.Get().Screen.GetAll(), minWidth, minHeight)
	win.UnMaximise()
	win.SetSize(placed.Width, placed.Height)
	win.SetPosition(placed.X, placed.Y)
	if placed.Maximised {
		win.Maximise()
	}
	return placed
}

func fit(at *Geometry, screens []*application.Screen, minWidth, minHeight int) *Geometry {
	monitors := make([]Monitor, 0, len(screens))
	for _, screen := range screens {
		if screen == nil {
			continue
		}
		area := screen.WorkArea
		monitors = append(monitors, Monitor{
			ID: screen.ID, Primary: screen.IsPrimary,
			Work: Rect{X: area.X, Y: area.Y, Width: area.Width, Height: area.Height},
		})
	}
	placed := Place(Rect{X: at.X, Y: at.Y, Width: at.Width, Height: at.Height}, at.Monitor, monitors, minWidth, minHeight)
	return &Geometry{X: placed.X, Y: placed.Y, Width: placed.Width, Height: placed.Height, Maximised: at.Maximised, Monitor: at.Monitor}
}

// MonitorOf names the screen nearest the middle of window, "" when there is none. It asks no window, so it also works
// after the GUI loop stopped, and on GTK 3, where the screen a window reports names the window and not the monitor.
func MonitorOf(window Rect, screens []*application.Screen) string {
	x, y := window.X+window.Width/2, window.Y+window.Height/2
	nearest, best := "", -1
	for _, screen := range screens {
		if screen == nil || screen.Bounds.IsEmpty() {
			continue
		}
		b := screen.Bounds
		dx := max(b.X-x, x-(b.X+b.Width-1), 0)
		dy := max(b.Y-y, y-(b.Y+b.Height-1), 0)
		if distance := dx*dx + dy*dy; best < 0 || distance < best {
			nearest, best = screen.ID, distance
		}
	}
	return nearest
}
