// shell/windows/track_test.go

package windows

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/smegg99/s99wails/v2/shell/windowstate"
)

const minWidth, minHeight = 640, 480

type fakeWindow struct {
	maximised     bool
	x, y          int
	width, height int
}

func (w fakeWindow) IsMaximised() bool { return w.maximised }

func (w fakeWindow) Position() (int, int) { return w.x, w.y }

func (w fakeWindow) Size() (int, int) { return w.width, w.height }

var twoScreens = []*application.Screen{
	{
		ID: "1", IsPrimary: true, Bounds: application.Rect{Width: 1920, Height: 1080},
		WorkArea: application.Rect{Width: 1920, Height: 1040},
	},
	nil,
	{
		ID: "2", Bounds: application.Rect{X: 1920, Width: 1280, Height: 800},
		WorkArea: application.Rect{X: 1920, Width: 1280, Height: 752},
	},
}

func TestAShownWindowIsPlacedFromWhereItIs(t *testing.T) {
	at, ok := placement(fakeWindow{x: 1920, y: -34, width: 1280, height: 820}, nil, twoScreens)
	if !ok || *at != (Geometry{X: 1920, Y: -34, Width: 1280, Height: 820, Monitor: "2"}) {
		t.Fatalf("placement = %+v, %v", at, ok)
	}
	if got, want := *fit(at, twoScreens, minWidth, minHeight), (Geometry{X: 1920, Width: 1280, Height: 752, Monitor: "2"}); got != want {
		t.Errorf("placed %+v, want %+v", got, want)
	}
	if at, ok := placement(fakeWindow{x: 10, y: 10, width: 900, height: 700}, nil, nil); !ok || at.Monitor != "" {
		t.Errorf("a window before any screen is listed = %+v, %v; want it placed on the primary", at, ok)
	}
	if _, ok := placement(fakeWindow{maximised: true, width: 1280, height: 820}, nil, twoScreens); ok {
		t.Error("a maximised window without a geometry was moved")
	}
	opened := &Geometry{X: 5, Y: 6, Width: 1000, Height: 700, Maximised: true}
	if at, ok := placement(fakeWindow{maximised: true}, opened, twoScreens); !ok || at != opened {
		t.Errorf("a window opened at a geometry = %+v, %v; want that geometry", at, ok)
	}
}

func TestTheFittedPlaceIsOnItsScreen(t *testing.T) {
	got := fit(&Geometry{X: 1900, Y: -20, Width: 1400, Height: 900, Maximised: true, Monitor: "2"}, twoScreens, minWidth, minHeight)
	if want := (Geometry{X: 1920, Width: 1280, Height: 752, Maximised: true, Monitor: "2"}); *got != want {
		t.Errorf("on its screen: %+v, want %+v", *got, want)
	}
	got = fit(&Geometry{X: 5000, Y: 5000, Width: 1280, Height: 820, Monitor: "gone"}, twoScreens, minWidth, minHeight)
	if want := (Geometry{X: 320, Y: 110, Width: 1280, Height: 820, Monitor: "gone"}); *got != want {
		t.Errorf("screen gone: %+v, want %+v", *got, want)
	}
}

func TestTheMonitorIsTheScreenNearestTheWindow(t *testing.T) {
	screens := []*application.Screen{
		{ID: "0", Bounds: application.Rect{Width: 1920, Height: 1080}},
		nil,
		{ID: "1", Bounds: application.Rect{X: 1920, Width: 2560, Height: 1440}},
	}
	for _, c := range []struct {
		name string
		at   Rect
		want string
	}{
		{"left", Rect{X: 100, Y: 100, Width: 1280, Height: 820}, "0"},
		{"right", Rect{X: 2400, Y: 200, Width: 1280, Height: 820}, "1"},
		{"across both, centre on the right", Rect{X: 1300, Y: 0, Width: 1280, Height: 820}, "1"},
		{"right of every screen", Rect{X: 5000, Y: 0, Width: 1280, Height: 820}, "1"},
		{"below the shorter screen", Rect{X: 360, Y: 890, Width: 1280, Height: 820}, "0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := MonitorOf(c.at, screens); got != c.want {
				t.Errorf("monitor %q, want %q", got, c.want)
			}
		})
	}
}

type memStore struct {
	state windowstate.State
	saves int
}

func (m *memStore) Load() (windowstate.State, bool, error) { return m.state, m.saves > 0, nil }

func (m *memStore) Save(state windowstate.State) error {
	m.state, m.saves = state, m.saves+1
	return nil
}

func TestTheSavedPlaceIsTheFittedOne(t *testing.T) {
	saved := &memStore{}
	store := &fittedStore{Store: saved}
	if err := store.Save(windowstate.State{X: 0, Y: -34, Width: 1280, Height: 820}); err != nil || saved.saves != 0 {
		t.Fatalf("a place from before the fit was saved: %+v, %v", saved.state, err)
	}
	if err := store.fit(&Geometry{X: 0, Y: 0, Width: 1280, Height: 752, Monitor: "1"}); err != nil {
		t.Fatal(err)
	}
	if want := (windowstate.State{X: 0, Y: 0, Width: 1280, Height: 752}); saved.saves != 1 || saved.state != want {
		t.Fatalf("after the fit the store holds %+v (%d saves), want %+v", saved.state, saved.saves, want)
	}
	moved := windowstate.State{X: 40, Y: 0, Width: 1100, Height: 700}
	if err := store.Save(moved); err != nil || saved.state != moved {
		t.Errorf("a move after the fit = %+v, %v; want %+v", saved.state, err, moved)
	}
}

func TestAWindowLeftInPlaceSavesFromItsFit(t *testing.T) {
	saved := &memStore{}
	store := &fittedStore{Store: saved}
	if err := store.fit(nil); err != nil || saved.saves != 0 {
		t.Fatalf("fit without a placement saved %+v, %v", saved.state, err)
	}
	maximised := windowstate.State{X: 10, Y: 10, Width: 1280, Height: 720, Maximised: true}
	if err := store.Save(maximised); err != nil || saved.state != maximised {
		t.Errorf("a save after the fit = %+v, %v; want %+v", saved.state, err, maximised)
	}
}
