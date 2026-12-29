// shell/windows/focus_test.go

package windows

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestFocusIsTheLastReadOfEachWindow(t *testing.T) {
	r := New()
	r.focus.follow("main", func() bool { return true })
	r.focus.follow("second", func() bool { return false })
	if !r.AnyFocused() {
		t.Error("main has focus, yet no window does")
	}
	r.focus.follow("main", func() bool { return false })
	if r.AnyFocused() {
		t.Error("both windows lost focus, yet one has it")
	}
	r.focus.follow("second", func() bool { return true })
	r.focus.forget("second")
	if r.AnyFocused() {
		t.Error("the closed window still has focus")
	}
}

func TestFocusIsReadWithoutWaitingOnAWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := New()
		r.focus.follow("main", func() bool { return true })
		busy := make(chan struct{})
		defer close(busy)
		go r.focus.follow("main", func() bool {
			<-busy
			return false
		})
		synctest.Wait()
		read := make(chan bool, 1)
		go func() { read <- r.AnyFocused() }()
		select {
		case focused := <-read:
			if !focused {
				t.Error("the focus is not the last read")
			}
		case <-time.After(time.Second):
			t.Fatal("reading the focus waited on a window")
		}
	})
}
