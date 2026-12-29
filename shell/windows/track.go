// shell/windows/track.go

package windows

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/smegg99/s99wails/v2/shell/windowstate"
)

// TrackPlace fits win to its screen when it is first shown, at geometry when that is given, and saves its place in
// store from then on, as windowstate.Track does; stop flushes once. Call it before win is shown.
func TrackPlace(win *application.WebviewWindow, geometry *Geometry, minWidth, minHeight int, store windowstate.Store, onError func(error)) (stop func()) {
	fitted := &fittedStore{Store: store}
	// GTK knows the real monitor layout only after the window is shown.
	var once sync.Once
	win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		once.Do(func() {
			var placed *Geometry
			if at, ok := placement(win, geometry, application.Get().Screen.GetAll()); ok {
				placed = PlaceWindow(win, at, minWidth, minHeight)
			}
			if err := fitted.fit(placed); err != nil && onError != nil {
				onError(err)
			}
		})
	})
	return windowstate.Track(win, fitted, windowstate.Options{OnError: onError})
}

type shownWindow interface {
	IsMaximised() bool
	Position() (int, int)
	Size() (int, int)
}

// placement is where a shown window goes. The default size or the last saved place may not fit this screen, so a
// window without a given geometry is placed too, unless it is maximised.
func placement(win shownWindow, geometry *Geometry, screens []*application.Screen) (*Geometry, bool) {
	if geometry != nil {
		return geometry, true
	}
	if win.IsMaximised() {
		return nil, false
	}
	x, y := win.Position()
	width, height := win.Size()
	monitor := MonitorOf(Rect{X: x, Y: y, Width: width, Height: height}, screens)
	return &Geometry{X: x, Y: y, Width: width, Height: height, Monitor: monitor}, true
}

// fittedStore drops saves until its window is fitted to the screen, so a place from before the fit is never stored.
type fittedStore struct {
	windowstate.Store
	// mu guards open. It also keeps a save from before the fit from landing after the fitted one.
	mu   sync.Mutex
	open bool
}

func (s *fittedStore) Save(state windowstate.State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.open {
		return nil
	}
	return s.Store.Save(state)
}

// placed is nil when the window was left where it was.
func (s *fittedStore) fit(placed *Geometry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open = true
	if placed == nil {
		return nil
	}
	return s.Store.Save(windowstate.State{X: placed.X, Y: placed.Y, Width: placed.Width, Height: placed.Height, Maximised: placed.Maximised})
}
