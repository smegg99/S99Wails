//go:build !linux && !windows

// platform/notify/notify_other.go

package notify

import (
	"context"
	"errors"
)

// Desktop is the sender on platforms this package has no notification transport for.
type Desktop struct{}

// New returns a sender whose every send is errors.ErrUnsupported.
func New(string) *Desktop { return &Desktop{} }

// Service is what the app registers with Wails on every platform; here it starts nothing.
type Service struct{}

// Service is the Wails service for this sender, which here binds and starts nothing.
func (*Desktop) Service() *Service { return &Service{} }

// Send reports errors.ErrUnsupported, or the context's error once it is done.
func (*Desktop) Send(ctx context.Context, _, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.ErrUnsupported
}

// SendAction is Send: no notification is shown, so activate never runs.
func (d *Desktop) SendAction(ctx context.Context, title, body, _ string, _ func()) error {
	return d.Send(ctx, title, body)
}

// Close has nothing to close.
func (*Desktop) Close() {}
