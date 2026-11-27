// shell/windows/service_test.go

package windows

import (
	"errors"
	"slices"
	"testing"
)

type closeSurface struct {
	name    string
	resumed bool
}

func (s *closeSurface) Name() string { return s.name }
func (*closeSurface) Show()          {}
func (*closeSurface) Hide()          {}
func (*closeSurface) Focus()         {}
func (*closeSurface) Focused() bool  { return false }
func (*closeSurface) Visible() bool  { return true }
func (*closeSurface) Close()         {}
func (s *closeSurface) Emit(event string, _ any) {
	if event == "window:resume" {
		s.resumed = true
	}
}

func closingService(t *testing.T) (*Service, *closeSurface, *closeSurface, *bool) {
	t.Helper()
	quit := false
	s := &Service{registry: New(), closeToken: map[string]string{}, closeEpoch: map[string]uint64{}, keep: func() error { return nil }, quit: func() { quit = true }}
	a, b := &closeSurface{name: "main"}, &closeSurface{name: "other"}
	if err := s.registry.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := s.registry.Add(b); err != nil {
		t.Fatal(err)
	}
	return s, a, b, &quit
}

func TestQuitWaitsForEveryWindowBeforeQuitting(t *testing.T) {
	s, _, _, quit := closingService(t)
	if RequestQuit(s) {
		t.Fatal("quit before flush")
	}
	if err := s.closeReady("main", s.closeToken["main"], true); err != nil {
		t.Fatal(err)
	}
	if *quit {
		t.Fatal("quit while another window was still flushing")
	}
	if err := s.closeReady("other", s.closeToken["other"], true); err != nil {
		t.Fatal(err)
	}
	if !*quit || !RequestQuit(s) {
		t.Fatal("all ready but quit not released")
	}
}

func TestFailedJournalKeepsAllWindowsOpenIncludingLateQuitReplies(t *testing.T) {
	s, a, b, quit := closingService(t)
	failure := errors.New("disk full")
	s.keep = func() error { return failure }
	RequestQuit(s)
	late := s.closeToken["other"]
	if err := s.closeReady("main", s.closeToken["main"], true); !errors.Is(err, failure) {
		t.Fatalf("failure: %v", err)
	}
	if err := s.closeReady("other", late, true); err != nil {
		t.Fatalf("late reply: %v", err)
	}
	if *quit || len(s.registry.List()) != 2 || !a.resumed || !b.resumed {
		t.Fatal("failed quit closed or froze a workspace")
	}
	s.keep = func() error { return nil }
	RequestQuit(s)
	_ = s.closeReady("main", s.closeToken["main"], true)
	_ = s.closeReady("other", s.closeToken["other"], true)
	if !*quit {
		t.Fatal("quit could not retry after recovery")
	}
}

func TestOwnerChangeDuringKeepInvalidatesClose(t *testing.T) {
	s, _, _, quit := closingService(t)
	s.owner = "before"
	dropped := false
	s.options.Drop = func(string, string) error { dropped = true; return nil }
	s.keep = func() error { SetOwner(s, "after"); return nil }
	RequestQuit(s)
	token := s.closeToken["main"]
	if err := s.closeReady("main", token, true); err != nil {
		t.Fatal(err)
	}
	if *quit || dropped || len(s.registry.List()) != 2 {
		t.Fatal("old close affected new workspace")
	}
}

type recordSurface struct {
	closeSurface
	events []string
}

func (s *recordSurface) Emit(event string, _ any) { s.events = append(s.events, event) }

func TestCloseAsksASecondaryWindowAndRefusesMain(t *testing.T) {
	s := &Service{registry: New(), closeToken: map[string]string{}, closeEpoch: map[string]uint64{},
		options: Options{Owner: func() string { return "me" }, Denied: errors.New("denied")}}
	main, other := &recordSurface{closeSurface: closeSurface{name: "main"}}, &recordSurface{closeSurface: closeSurface{name: "other"}}
	for _, surface := range []Surface{main, other} {
		if err := s.registry.Add(surface); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.close("main", "me"); !errors.Is(err, ErrWindow) || len(main.events) != 0 {
		t.Fatalf("main: %v %v", err, main.events)
	}
	if err := s.close("other", "someone"); err == nil {
		t.Fatal("another owner closed a window")
	}
	if err := s.close("other", "me"); err != nil || len(other.events) != 1 || other.events[0] != "window:close" || s.closeToken["other"] == "" {
		t.Fatalf("other: %v %v", err, other.events)
	}
	if err := s.close("other", "me"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second close while the first is in flight: %v", err)
	}
}

// shownSurface is a window that is shown or hidden, like a native one.
type shownSurface struct {
	closeSurface
	visible, focused bool
}

func (s *shownSurface) Show()         { s.visible = true }
func (s *shownSurface) Hide()         { s.visible = false }
func (s *shownSurface) Focus()        { s.focused = true }
func (s *shownSurface) Visible() bool { return s.visible }

func shownService(t *testing.T) (*Service, *shownSurface, *shownSurface) {
	t.Helper()
	s := NewService(Options{Owner: func() string { return "me" }})
	s.quit = func() {}
	main, other := &shownSurface{closeSurface: closeSurface{name: "main"}, visible: true}, &shownSurface{closeSurface: closeSurface{name: "other"}, visible: true}
	for _, surface := range []Surface{main, other} {
		if err := s.registry.Add(surface); err != nil {
			t.Fatal(err)
		}
	}
	return s, main, other
}

// The tray icon click must not hide a page's question about a quit (unsent edits, a silent server).
func TestToggleBringsTheWindowsForwardWhileAQuitWaitsOnThePages(t *testing.T) {
	s, main, other := shownService(t)
	s.registry.Toggle()
	if main.visible || other.visible {
		t.Fatal("toggle outside a quit did not hide the windows")
	}
	s.registry.Toggle()
	RequestQuit(s)
	main.focused = false
	s.registry.Toggle()
	if !main.visible || !other.visible || !main.focused {
		t.Fatalf("toggle while the quit waits: main shown=%v focused=%v, other shown=%v; want all shown, main in front", main.visible, main.focused, other.visible)
	}
	if err := s.closeReady("main", s.closeToken["main"], true); err != nil {
		t.Fatal(err)
	}
	main.focused = false
	s.registry.Toggle()
	if !main.visible || !other.visible || !main.focused {
		t.Fatal("toggle hid the windows while a page has still not answered")
	}
	if err := s.closeReady("other", s.closeToken["other"], false); err != nil {
		t.Fatal(err)
	}
	s.registry.Toggle()
	if main.visible || other.visible {
		t.Fatal("toggle after the quit was called off did not hide the windows")
	}
}

func TestMainCloseHidesOrQuitsOutsideAQuit(t *testing.T) {
	s, main, other := shownService(t)
	s.policy = func() ClosePolicy { return ClosePolicy{Main: MainCloseAll, Tray: true} }
	s.closeMain()
	if main.visible || other.visible || s.quitting {
		t.Fatalf("close to tray: main shown=%v, other shown=%v, quitting=%v; want both hidden, no quit", main.visible, other.visible, s.quitting)
	}
	s.registry.ShowAll()
	s.policy = func() ClosePolicy { return ClosePolicy{Main: MainCloseAll} }
	s.closeMain()
	if !s.quitting || s.closeToken["main"] == "" || s.closeToken["other"] == "" {
		t.Fatal("close without the tray did not ask the pages to quit")
	}
}

// Main's close button must not hide a page's question about a quit, with close to tray on or off.
func TestMainCloseBringsTheWindowsForwardWhileAQuitWaitsOnThePages(t *testing.T) {
	for _, toTray := range []bool{true, false} {
		s, main, other := shownService(t)
		RequestQuit(s)
		main.focused = false
		s.policy = func() ClosePolicy { return ClosePolicy{Main: MainCloseAll, Tray: toTray} }
		s.closeMain()
		if !main.visible || !other.visible || !main.focused {
			t.Errorf("close to tray %v: main shown=%v focused=%v, other shown=%v; want all shown, main in front", toTray, main.visible, main.focused, other.visible)
		}
	}
}

// Once every page answered, nothing waits: the closes Wails sends its windows while it quits do not bring them back.
func TestMainCloseHidesOnceEveryPageAnswered(t *testing.T) {
	s, main, other := shownService(t)
	quit := false
	s.quit = func() { quit = true }
	RequestQuit(s)
	for _, name := range []string{"main", "other"} {
		if err := s.closeReady(name, s.closeToken[name], true); err != nil {
			t.Fatal(err)
		}
	}
	s.policy = func() ClosePolicy { return ClosePolicy{Main: MainCloseAll, Tray: true} }
	s.closeMain()
	if !quit || main.visible || other.visible {
		t.Fatalf("quit=%v, main shown=%v, other shown=%v; want the quit run and the windows hidden", quit, main.visible, other.visible)
	}
}

func TestDragImageReachesOnlyItsOwnDragOnce(t *testing.T) {
	s := &Service{registry: New()}
	d := &nativeDrag{id: "d", source: "main", tab: "a"}
	s.drag = d
	if _, err := s.dragImage("main", "d", "not base64!", 2, 16, 16); !errors.Is(err, ErrTransfer) {
		t.Fatalf("bad png: %v", err)
	}
	_, _ = s.dragImage("other", "d", "iVBORw0K", 2, 16, 16)
	_, _ = s.dragImage("main", "old", "iVBORw0K", 2, 16, 16)
	if image, seen := s.pendingImage(d, 0); image != nil || seen != 0 {
		t.Fatal("an image from another window or drag was taken")
	}
	if _, err := s.dragImage("main", "d", "iVBORw0K", 0, 16, 12); err != nil {
		t.Fatal(err)
	}
	image, seen := s.pendingImage(d, 0)
	if image == nil || seen != 1 || image.scale != 1 || image.x != 16 || image.y != 12 || len(image.png) != 6 {
		t.Fatalf("image: %+v %d", image, seen)
	}
	if again, _ := s.pendingImage(d, seen); again != nil {
		t.Fatal("the same image was handed over twice")
	}
}

// askSurface is a shown window that records what it was told.
type askSurface struct {
	shownSurface
	events []string
}

func (s *askSurface) Emit(event string, _ any) { s.events = append(s.events, event) }

func policyService(t *testing.T, policy ClosePolicy) (*Service, *askSurface, *shownSurface) {
	t.Helper()
	s := NewService(Options{Owner: func() string { return "me" }})
	s.quit = func() {}
	s.policy = func() ClosePolicy { return policy }
	main := &askSurface{shownSurface: shownSurface{closeSurface: closeSurface{name: "main"}, visible: true}}
	other := &shownSurface{closeSurface: closeSurface{name: "other"}, visible: true}
	for _, surface := range []Surface{main, other} {
		if err := s.registry.Add(surface); err != nil {
			t.Fatal(err)
		}
	}
	return s, main, other
}

func TestMainCloseOnlyHidesMainAndKeepsTheOtherWindows(t *testing.T) {
	s, main, other := policyService(t, ClosePolicy{Main: MainCloseOnly})
	s.closeMain()
	if main.visible || !other.visible || s.quitting {
		t.Fatalf("main shown=%v, other shown=%v, quitting=%v; want main hidden, other shown, no quit", main.visible, other.visible, s.quitting)
	}
}

func TestMainCloseAskAsksMainWhileAnotherWindowIsShown(t *testing.T) {
	s, main, other := policyService(t, ClosePolicy{Main: MainCloseAsk})
	s.closeMain()
	if !main.visible || len(main.events) != 1 || main.events[0] != eventMainCloseAsk || s.quitting {
		t.Fatalf("main shown=%v events=%v quitting=%v; want main asked, nothing closed", main.visible, main.events, s.quitting)
	}
	other.visible = false
	main.events = nil
	s.closeMain()
	if slices.Contains(main.events, eventMainCloseAsk) || !s.quitting {
		t.Fatalf("alone: events=%v quitting=%v; want no question and a quit", main.events, s.quitting)
	}
}

func TestMainCloseAnswerClosesMainOrEverything(t *testing.T) {
	s, main, other := policyService(t, ClosePolicy{Main: MainCloseAsk, Tray: true})
	if err := s.closeMainAnswer("other", false); !errors.Is(err, ErrWindow) {
		t.Fatalf("another window answered main's question: %v", err)
	}
	if err := s.closeMainAnswer("main", false); err != nil || main.visible || !other.visible {
		t.Fatalf("only main: %v main=%v other=%v", err, main.visible, other.visible)
	}
	main.visible = true
	if err := s.closeMainAnswer("main", true); err != nil || main.visible || other.visible || s.quitting {
		t.Fatalf("all, tray on: %v main=%v other=%v quitting=%v; want all hidden to the tray", err, main.visible, other.visible, s.quitting)
	}
}

func TestMainCloseAllHidesToTheTrayOrQuits(t *testing.T) {
	s, main, other := policyService(t, ClosePolicy{Main: MainCloseAll, Tray: true})
	s.closeMain()
	if main.visible || other.visible || s.quitting {
		t.Fatal("close all with the tray on did not hide every window")
	}
	s, _, _ = policyService(t, ClosePolicy{Main: MainCloseAll})
	s.closeMain()
	if !s.quitting {
		t.Fatal("close all with the tray off did not quit")
	}
}

func TestLastWindowClosedWhileMainIsHiddenEndsTheApp(t *testing.T) {
	s, main, other := policyService(t, ClosePolicy{Main: MainCloseOnly})
	main.visible = false
	other.visible = false
	s.lastClosed()
	if !s.quitting {
		t.Fatal("the last window closed with main hidden and no tray did not quit")
	}
	s, main, other = policyService(t, ClosePolicy{Main: MainCloseOnly, Tray: true})
	main.visible, other.visible = false, false
	s.lastClosed()
	if s.quitting {
		t.Fatal("with the tray on the app quit instead of staying in the tray")
	}
	s, main, _ = policyService(t, ClosePolicy{Main: MainCloseOnly})
	main.visible = false
	s.lastClosed()
	if s.quitting {
		t.Fatal("a window is still shown, yet the app quit")
	}
}

func TestToggleBringsHiddenMainBackWhileOthersAreShown(t *testing.T) {
	s, main, other := policyService(t, ClosePolicy{Main: MainCloseOnly})
	main.visible = false
	s.registry.Toggle()
	if !main.visible || !other.visible {
		t.Fatalf("main shown=%v other shown=%v; want main brought back, other kept", main.visible, other.visible)
	}
}
