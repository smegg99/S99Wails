//go:build windows

// platform/notify/notify_windows_test.go

package notify

import (
	"errors"
	"io"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// A toast sent before Wails registered the app says why and leaves nothing waiting for a click.
func TestAToastBeforeRegistrationSaysWhy(t *testing.T) {
	desktop := New("Example")
	if desktop.Service() == nil {
		t.Fatal("no service registers the app for toasts")
	}
	if err := desktop.Send(t.Context(), "Plan 2027", "Ready"); !errors.Is(err, errNotRegistered) {
		t.Errorf("Send = %v, want %v", err, errNotRegistered)
	}
	if err := desktop.SendAction(t.Context(), "Plan 2027", "Ready", "Jobs", func() {}); !errors.Is(err, errNotRegistered) {
		t.Errorf("SendAction = %v, want %v", err, errNotRegistered)
	}
	if len(desktop.actions) != 0 {
		t.Errorf("actions = %d, want none", len(desktop.actions))
	}
}

// A clicked toast runs what it was sent with once; one from an earlier run, or a broken reply, runs nothing.
func TestAClickedToastRunsItsActionOnce(t *testing.T) {
	desktop := New("Example")
	runs := 0
	desktop.actions["job-7"] = func() { runs++ }
	click := func(id string, err error) {
		desktop.activated(notifications.NotificationResult{Response: notifications.NotificationResponse{ID: id}, Error: err})
	}
	click("job-7", errors.New("failed to decode base64 payload"))
	if runs != 0 {
		t.Fatalf("a broken reply ran the action")
	}
	click("job-7", nil)
	click("job-7", nil)
	click("from-an-earlier-run", nil)
	if runs != 1 {
		t.Errorf("runs = %d, want 1", runs)
	}
}

// Close is final, as on Linux: later sends fail and a waiting click runs nothing.
func TestCloseIsFinal(t *testing.T) {
	desktop := New("Example")
	runs := 0
	desktop.actions["job-7"] = func() { runs++ }
	desktop.Close()
	if err := desktop.Send(t.Context(), "closed", "body"); !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("Send after Close = %v, want %v", err, io.ErrClosedPipe)
	}
	desktop.activated(notifications.NotificationResult{Response: notifications.NotificationResponse{ID: "job-7"}})
	if runs != 0 {
		t.Errorf("a click after Close ran the action")
	}
}
