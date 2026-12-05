//go:build windows

// platform/notify/notify_windows.go

package notify

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// actionCategory gives a toast with somewhere to go its one button; Wails keeps categories per application.
const actionCategory = "s99wails-notify-open"

// errNotRegistered is a toast sent before Wails registered the app for toasts.
var errNotRegistered = errors.New("notify: the app is not registered for toasts yet")

// Desktop shows notifications as Windows toasts through Wails' notification service.
type Desktop struct {
	toasts *notifications.NotificationService

	// mu guards registered, closed and actions, which the toast service's startup and clicks change from other goroutines.
	mu sync.Mutex
	// registered is why the app could not register for toasts; nil once it has.
	registered error
	closed     bool
	// actions are what clicking each toast of this run runs, by toast id.
	actions map[string]func()
}

// New ignores app: Windows shows every toast under the Wails application's Name.
func New(string) *Desktop {
	return &Desktop{toasts: notifications.New(), registered: errNotRegistered, actions: map[string]func(){}}
}

// Service is what the app registers with Wails, so the app is registered for toasts while Wails starts.
func (d *Desktop) Service() *Service { return &Service{desktop: d} }

// Send shows a toast with a title and one line.
func (d *Desktop) Send(ctx context.Context, title, body string) error {
	return d.send(ctx, title, body, "", nil)
}

// SendAction shows a toast whose click, or its one button named label, runs activate.
func (d *Desktop) SendAction(ctx context.Context, title, body, label string, activate func()) error {
	return d.send(ctx, title, body, label, activate)
}

// Close makes every later send fail and forgets the clicks still waiting; Wails stops the toast service itself.
func (d *Desktop) Close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	clear(d.actions)
}

func (d *Desktop) send(ctx context.Context, title, body, label string, activate func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	closed, err := d.closed, d.registered
	d.mu.Unlock()
	if closed {
		return io.ErrClosedPipe
	}
	if err != nil {
		return err
	}
	options := notifications.NotificationOptions{ID: rand.Text(), Title: title, Body: body}
	if activate == nil {
		return d.toasts.SendNotification(options)
	}
	if err := d.toasts.RegisterNotificationCategory(notifications.NotificationCategory{
		ID: actionCategory, Actions: []notifications.NotificationAction{{ID: "open", Title: label}},
	}); err != nil {
		return err
	}
	d.mu.Lock()
	d.actions[options.ID] = activate
	d.mu.Unlock()
	options.CategoryID = actionCategory
	if err := d.toasts.SendNotificationWithActions(options); err != nil {
		d.mu.Lock()
		delete(d.actions, options.ID)
		d.mu.Unlock()
		return err
	}
	return nil
}

// activated runs what a clicked toast opens, once; a toast from an earlier run has nothing to run.
func (d *Desktop) activated(result notifications.NotificationResult) {
	if result.Error != nil {
		return
	}
	d.mu.Lock()
	activate := d.actions[result.Response.ID]
	delete(d.actions, result.Response.ID)
	d.mu.Unlock()
	if activate != nil {
		activate()
	}
}

// Service registers the app for toasts while Wails starts; it binds nothing for the frontend.
type Service struct{ desktop *Desktop }

// ServiceName names the service in Wails' logs.
func (s *Service) ServiceName() string { return "notify" }

// ServiceStartup never fails the app: without toasts it runs on, and every toast reports why.
func (s *Service) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	err := s.desktop.toasts.ServiceStartup(ctx, options)
	if err == nil {
		s.desktop.toasts.OnNotificationResponse(s.desktop.activated)
	}
	s.desktop.mu.Lock()
	s.desktop.registered = err
	s.desktop.mu.Unlock()
	return nil
}

// ServiceShutdown stops the toast service, if the app registered for toasts.
func (s *Service) ServiceShutdown() error {
	s.desktop.mu.Lock()
	registered := s.desktop.registered == nil
	s.desktop.mu.Unlock()
	if !registered {
		return nil
	}
	return s.desktop.toasts.ServiceShutdown()
}
