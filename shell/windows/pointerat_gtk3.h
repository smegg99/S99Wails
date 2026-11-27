// shell/windows/pointerat_gtk3.h
// Which of the app's windows the pointer is over, asked at the release of a drag. The grab that followed the drag
// has ended, so GDK knows the window the pointer entered (on Wayland from the compositor's enter, read just after
// the release; on X11 from the server) and where in it.
#include <gtk/gtk.h>
#include "grab_gtk3.h"

// s99PointerWindow runs on GTK's GUI thread. natives are the app's GtkWindows. It returns the index of the one whose
// toplevel holds the pointer and sets x, y to the pointer in its WebKitWebView, in logical pixels; -1 when the
// pointer is over none of them (another program, the desktop). GDK gives a window's pointer position only for the
// window the pointer is over on Wayland, so the webview is asked after the match.
static int s99PointerWindow(void **natives, int count, double *x, double *y) {
 GdkDisplay *display = gdk_display_get_default();
 if (!display) return -1;
 GdkDevice *pointer = gdk_seat_get_pointer(gdk_display_get_default_seat(display));
 GdkWindow *at = pointer ? gdk_device_get_window_at_position(pointer, NULL, NULL) : NULL;
 if (!at) return -1;
 GdkWindow *top = gdk_window_get_effective_toplevel(at);
 for (int i = 0; i < count; i++) {
  if (!natives[i] || !GTK_IS_WINDOW(natives[i])) continue;
  GdkWindow *own = gtk_widget_get_window(GTK_WIDGET(natives[i]));
  if (!own || gdk_window_get_effective_toplevel(own) != top) continue;
  GtkWidget *view = s99GrabView(GTK_WIDGET(natives[i]));
  GdkWindow *window = view ? gtk_widget_get_window(view) : NULL;
  if (!window) return -1;
  gdk_window_get_device_position_double(window, pointer, x, y, NULL);
  return i;
 }
 return -1;
}
