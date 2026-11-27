// shell/windows/registry_test.go

package windows

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

type fake struct {
	name   string
	mu     sync.Mutex
	events []string
}

func (f *fake) Name() string { return f.name }
func (*fake) Show()          {}
func (*fake) Hide()          {}
func (*fake) Focus()         {}
func (*fake) Focused() bool  { return false }
func (*fake) Visible() bool  { return true }
func (*fake) Close()         {}
func (f *fake) Emit(event string, _ any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, event)
}
func registry(t *testing.T) (*Registry, *fake, *fake) {
	t.Helper()
	r := New()
	a, b := &fake{name: "main"}, &fake{name: "other"}
	if err := r.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(b); err != nil {
		t.Fatal(err)
	}
	return r, a, b
}
func TestSourceIsRetainedUntilTheDestinationAcknowledges(t *testing.T) {
	r, source, target := registry(t)
	offer, err := r.Move("main", "other", "tab:1", 2, json.RawMessage(`{"draft":"unfinished"}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(target.events) != 0 {
		t.Fatal("sent into unready webview")
	}
	pending, err := r.Ready("other", "School")
	if err != nil || len(pending) != 1 || pending[0].ID != offer.ID {
		t.Fatalf("ready: %v %v", pending, err)
	}
	if r.canClose("main") || r.canClose("other") {
		t.Fatal("destroyed transfer participant")
	}
	if err := r.Claim("main", offer.ID); err == nil {
		t.Fatal("source acknowledged itself")
	}
	if err := r.Released("main", offer.ID); err == nil {
		t.Fatal("released before claim")
	}
	if err := r.Claim("other", offer.ID); err != nil {
		t.Fatal(err)
	}
	if len(source.events) != 1 || source.events[0] != "tab:release" {
		t.Fatal("release not routed to source")
	}
	replay, _ := r.Ready("main", "Lessons")
	if len(replay) != 1 || !replay[0].Claimed {
		t.Fatal("missed release could not recover")
	}
	if err := r.Released("main", offer.ID); err != nil {
		t.Fatal(err)
	}
	if !r.canClose("main") || !r.canClose("other") {
		t.Fatal("finished transfer retained")
	}
}

// A group torn off into a new window waits there for its page; Ready replays it in the order it was sent, which is
// the source strip's order.
func TestReadyReplaysOffersInTheOrderTheyWereMade(t *testing.T) {
	r, _, _ := registry(t)
	want := []string{}
	for i := range 32 {
		tab := fmt.Sprintf("tab:%d", i)
		if _, err := r.Move("main", "other", tab, i, json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
		want = append(want, tab)
	}
	pending, err := r.Ready("other", "School")
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, offer := range pending {
		got = append(got, offer.Tab)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("replayed %v, want %v", got, want)
	}
}

func TestConcurrentMovesOfOneTabKeepOneOwner(t *testing.T) {
	r, _, _ := registry(t)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { _, err := r.Move("main", "other", "tab:1", 1, json.RawMessage(`{}`)); results <- err })
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if err != ErrBusy {
			t.Fatal(err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d transfers", accepted)
	}
}

// focusFake is a window whose keyboard focus the test sets.
type focusFake struct {
	fake
	focused bool
}

func (f *focusFake) Focused() bool { return f.focused }

func TestFrontIsTheReadyWindowWithTheFocus(t *testing.T) {
	r := New()
	main, other := &focusFake{fake: fake{name: "main"}}, &focusFake{fake: fake{name: "tab-b"}}
	for _, surface := range []Surface{main, other} {
		if err := r.Add(surface); err != nil {
			t.Fatal(err)
		}
	}
	if front := r.Front(); front != "" {
		t.Fatalf("no window focused: front %q, want none", front)
	}
	other.focused = true
	if front := r.Front(); front != "" {
		t.Fatalf("focused window not ready: front %q, want none so the ready windows answer", front)
	}
	for _, name := range []string{"main", "tab-b"} {
		if _, err := r.Ready(name, name); err != nil {
			t.Fatal(err)
		}
	}
	if front := r.Front(); front != "tab-b" {
		t.Fatalf("other window focused and ready: front %q, want tab-b", front)
	}
	other.focused, main.focused = false, true
	if front := r.Front(); front != "main" {
		t.Fatalf("main focused and ready: front %q, want main", front)
	}
}

// lockingFake reads the registry while it is asked for focus, as a native surface waits on the main thread.
type lockingFake struct {
	fake
	registry *Registry
}

func (f *lockingFake) Focused() bool { return len(f.registry.List()) > 0 }

func TestFrontAsksTheSurfacesOutsideTheRegistryLock(t *testing.T) {
	r := New()
	if err := r.Add(&lockingFake{fake: fake{name: "main"}, registry: r}); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() { done <- r.Front() }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Front held the registry lock while it asked a surface")
	}
}

func TestCancelledMoveKeepsTheSourceAndFreesTheWindows(t *testing.T) {
	r, source, target := registry(t)
	_, _ = r.Ready("other", "School")
	offer, err := r.Move("main", "other", "tab:1", 1, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel("other", offer.ID); err == nil {
		t.Fatal("target cancelled source transfer")
	}
	if err := r.Cancel("main", offer.ID); err != nil {
		t.Fatal(err)
	}
	if len(source.events) != 1 || source.events[0] != "tab:cancelled" || len(target.events) != 2 || target.events[1] != "tab:cancel" {
		t.Fatal("wrong cancellation routing")
	}
	if !r.canClose("main") {
		t.Fatal("cancelled transfer blocked close")
	}
}
