// shell/windows/registry.go

// Package windows coordinates native surfaces and acknowledged view transfers.
// It stores no application data, documents or credentials.
package windows

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

var (
	ErrWindow   = errors.New("windows: unknown window")
	ErrTransfer = errors.New("windows: invalid transfer")
	ErrBusy     = errors.New("windows: a transfer is still in progress")
)

// Surface is the native behavior the registry needs, replaceable in tests.
type Surface interface {
	Name() string
	Show()
	Hide()
	Focus()
	Focused() bool
	Visible() bool
	Emit(string, any)
	Close()
}

// Info names a workspace window; Label is supplied by its own frontend.
type Info struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Ready bool   `json:"ready"`
}

// Offer stays Source's until Target acknowledges its view; Payload is transient and never logged or stored.
type Offer struct {
	ID      string          `json:"id"`
	Source  string          `json:"source"`
	Target  string          `json:"target"`
	Tab     string          `json:"tab"`
	Slot    int             `json:"slot"`
	Payload json.RawMessage `json:"payload"`
	Claimed bool            `json:"claimed"`
	// made counts the offers in the order Move created them, so Ready replays a group in its order.
	made uint64
}

type entry struct {
	surface Surface
	info    Info
}

// Registry serializes movement independently of Wails' binding goroutines.
type Registry struct {
	mu      sync.Mutex
	entries map[string]*entry
	offers  map[string]Offer
	made    uint64
	// waiting, set by NewService, reports a quit that waits on the pages; hiding then shows every window instead, so a page's question stays in sight.
	waiting func() bool
	focus   focus
}

func New() *Registry {
	return &Registry{entries: map[string]*entry{}, offers: map[string]Offer{}, focus: focus{windows: map[string]bool{}}}
}

// Name produces an unguessable native name, independent of a tab's display label.
func Name() string { return "tab-" + token() }
func token() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(value[:])
}

func (r *Registry) Add(surface Surface) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := surface.Name()
	if name == "" || r.entries[name] != nil {
		return ErrWindow
	}
	r.entries[name] = &entry{surface: surface, info: Info{Name: name}}
	return nil
}

// Ready also replays outstanding handshakes after a webview reload, in the order they were made.
func (r *Registry) Ready(name, label string) ([]Offer, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.entries[name]
	if e == nil {
		return nil, ErrWindow
	}
	e.info.Ready, e.info.Label = true, label
	out := []Offer{}
	for _, offer := range r.offers {
		if offer.Source == name || offer.Target == name {
			out = append(out, clone(offer))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].made < out[j].made })
	return out, nil
}

// ready reports whether name's page has called Ready since the account last changed.
func (r *Registry) ready(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.entries[name]
	return e != nil && e.info.Ready
}

func (r *Registry) List() []Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Info, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e.info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Reset withdraws all transfers and readiness when the workspace owner changes; surfaces stay until the owner restores.
func (r *Registry) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.offers = map[string]Offer{}
	for _, e := range r.entries {
		e.info.Ready = false
	}
}

func clone(offer Offer) Offer {
	offer.Payload = append(json.RawMessage(nil), offer.Payload...)
	return offer
}

func (r *Registry) Move(source, target, tab string, slot int, payload json.RawMessage) (Offer, error) {
	if source == target || tab == "" || !json.Valid(payload) {
		return Offer{}, ErrTransfer
	}
	r.mu.Lock()
	from, to := r.entries[source], r.entries[target]
	if from == nil || to == nil {
		r.mu.Unlock()
		return Offer{}, ErrWindow
	}
	for _, offer := range r.offers {
		if offer.Source == source && offer.Tab == tab {
			r.mu.Unlock()
			return Offer{}, ErrBusy
		}
	}
	r.made++
	offer := Offer{ID: token(), Source: source, Target: target, Tab: tab, Slot: slot, Payload: append(json.RawMessage(nil), payload...), made: r.made}
	r.offers[offer.ID] = offer
	ready, surface := to.info.Ready, to.surface
	r.mu.Unlock()
	if ready {
		surface.Emit(eventTabArrive, clone(offer))
	}
	return clone(offer), nil
}

// Claim lets only the destination release the original view; repeats are harmless and a release missed in a reload is replayed.
func (r *Registry) Claim(target, id string) error {
	r.mu.Lock()
	offer, ok := r.offers[id]
	if !ok || offer.Target != target {
		r.mu.Unlock()
		return ErrTransfer
	}
	source := r.entries[offer.Source]
	if source == nil {
		r.mu.Unlock()
		return ErrWindow
	}
	offer.Claimed = true
	r.offers[id] = offer
	surface := source.surface
	r.mu.Unlock()
	surface.Emit(eventTabRelease, clone(offer))
	return nil
}

// Released forgets the payload only after the original view has been removed.
func (r *Registry) Released(source, id string) error {
	r.mu.Lock()
	offer, ok := r.offers[id]
	if !ok {
		r.mu.Unlock()
		return nil
	}
	if offer.Source != source || !offer.Claimed {
		r.mu.Unlock()
		return ErrTransfer
	}
	delete(r.offers, id)
	from, to := r.entries[offer.Source], r.entries[offer.Target]
	r.mu.Unlock()
	if from != nil {
		from.surface.Emit(eventTabDone, id)
	}
	if to != nil {
		to.surface.Emit(eventTabDone, id)
	}
	return nil
}

// Cancel keeps the original and withdraws a destination that has not claimed it.
func (r *Registry) Cancel(source, id string) error {
	r.mu.Lock()
	offer, ok := r.offers[id]
	if !ok || offer.Source != source || offer.Claimed {
		r.mu.Unlock()
		return ErrTransfer
	}
	delete(r.offers, id)
	target := r.entries[offer.Target]
	from := r.entries[offer.Source]
	r.mu.Unlock()
	if target != nil {
		target.surface.Emit(eventTabCancel, id)
	}
	if from != nil {
		from.surface.Emit(eventTabCancelled, clone(offer))
	}
	return nil
}

// canClose refuses to destroy either side of an unfinished transfer.
func (r *Registry) canClose(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, offer := range r.offers {
		if offer.Source == name || offer.Target == name {
			return false
		}
	}
	return r.entries[name] != nil
}

func (r *Registry) Remove(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, offer := range r.offers {
		if offer.Source == name || offer.Target == name {
			return ErrBusy
		}
	}
	if r.entries[name] == nil {
		return ErrWindow
	}
	delete(r.entries, name)
	return nil
}

func (r *Registry) surfaces() []Surface {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Surface, 0, len(r.entries))
	for _, e := range r.entries {
		out = append(out, e.surface)
	}
	return out
}

// Front names the window with the keyboard focus, "" when none has it or its page is not ready, so a page not listening yet silences no other.
func (r *Registry) Front() string {
	r.mu.Lock()
	windows := make([]entry, 0, len(r.entries))
	for _, e := range r.entries {
		windows = append(windows, *e)
	}
	r.mu.Unlock()
	// Asked outside r.mu: a native surface waits on the main thread for its focus.
	sort.Slice(windows, func(i, j int) bool { return windows[i].info.Name < windows[j].info.Name })
	for _, window := range windows {
		if !window.surface.Focused() {
			continue
		}
		if !window.info.Ready {
			return ""
		}
		return window.info.Name
	}
	return ""
}

// AnyFocused reports whether a window given to Register has the keyboard focus. It answers from their focus events and never waits on a window.
func (r *Registry) AnyFocused() bool { return r.focus.any.Load() }

func (r *Registry) ShowAll() {
	for _, s := range r.surfaces() {
		s.Show()
	}
	r.Focus("main")
}
func (r *Registry) hideAll() {
	// Asked before r.mu is taken: the hook takes the service's lock, which Service.Ready holds while it calls into the registry.
	if r.waiting != nil && r.waiting() {
		r.ShowAll()
		return
	}
	for _, s := range r.surfaces() {
		s.Hide()
	}
}

// hide hides one window.
func (r *Registry) hide(name string) {
	for _, s := range r.surfaces() {
		if s.Name() == name {
			s.Hide()
			return
		}
	}
}

// othersShown reports a shown window other than name.
func (r *Registry) othersShown(name string) bool {
	for _, s := range r.surfaces() {
		if s.Name() != name && s.Visible() {
			return true
		}
	}
	return false
}

// anyShown reports a shown window.
func (r *Registry) anyShown() bool { return r.othersShown("") }

// Toggle hides every window when main and the others are shown, and shows them all when main is hidden or none is; while
// a quit waits on the pages it only shows them.
func (r *Registry) Toggle() {
	for _, s := range r.surfaces() {
		if s.Name() == "main" && !s.Visible() {
			r.ShowAll()
			return
		}
	}
	for _, s := range r.surfaces() {
		if s.Visible() {
			r.hideAll()
			return
		}
	}
	r.ShowAll()
}
func (r *Registry) Focus(name string) {
	for _, s := range r.surfaces() {
		if s.Name() == name {
			s.Show()
			s.Focus()
			return
		}
	}
}
func (r *Registry) Emit(name, event string, payload any) {
	for _, s := range r.surfaces() {
		if s.Name() == name {
			s.Emit(event, payload)
			return
		}
	}
}
