// shell/windows/testdata/pointerat.c
// s99PointerWindow on X11: the app window under the pointer and the pointer in its webview, or none.
#include "../pointerat_gtk3.h"
#include <assert.h>
#include <stdio.h>

// The Go side receives grab reports; this program starts no grab.
void s99wailsGrab(uintptr_t handle, int type, int button, int held, double x, double y, int width, int height) {}

// A stand-in for WebKit's webview, found by its type name like the real one: a widget with its own GdkWindow.
typedef GtkEventBox WebKitWebView;
typedef GtkEventBoxClass WebKitWebViewClass;
G_DEFINE_TYPE(WebKitWebView, webkit_web_view, GTK_TYPE_EVENT_BOX)
static void webkit_web_view_class_init(WebKitWebViewClass *class) {}
static void webkit_web_view_init(WebKitWebView *view) { gtk_event_box_set_visible_window(GTK_EVENT_BOX(view), TRUE); }

static void settle(void) {
 gdk_display_sync(gdk_display_get_default());
 while (gtk_events_pending()) gtk_main_iteration();
}

// window opens a 200 x 150 window at x, y with a 30 high bar above its webview.
static GtkWidget *window(int x, int y) {
 GtkWidget *w = gtk_window_new(GTK_WINDOW_TOPLEVEL);
 gtk_window_set_decorated(GTK_WINDOW(w), FALSE);
 gtk_window_set_default_size(GTK_WINDOW(w), 200, 150);
 gtk_window_move(GTK_WINDOW(w), x, y);
 GtkWidget *box = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
 GtkWidget *bar = gtk_drawing_area_new();
 gtk_widget_set_size_request(bar, 200, 30);
 gtk_box_pack_start(GTK_BOX(box), bar, FALSE, FALSE, 0);
 gtk_box_pack_start(GTK_BOX(box), g_object_new(webkit_web_view_get_type(), NULL), TRUE, TRUE, 0);
 gtk_container_add(GTK_CONTAINER(w), box);
 gtk_widget_show_all(w);
 return w;
}

static int at(void **natives, int count, int px, int py, double *x, double *y) {
 GdkDisplay *display = gdk_display_get_default();
 gdk_device_warp(gdk_seat_get_pointer(gdk_display_get_default_seat(display)), gdk_display_get_default_screen(display), px, py);
 settle();
 *x = *y = -1000;
 return s99PointerWindow(natives, count, x, y);
}

int main(int argc, char **argv) {
 gtk_init(&argc, &argv);
 GtkWidget *a = window(0, 0), *b = window(300, 200);
 settle();
 int ax, ay, bx, by;
 gdk_window_get_origin(gtk_widget_get_window(a), &ax, &ay);
 gdk_window_get_origin(gtk_widget_get_window(b), &bx, &by);
 assert(ax == 0 && ay == 0 && bx == 300 && by == 200);
 void *natives[] = {NULL, a, b};
 double x, y;

 // Over b's webview: b, in webview coordinates below the bar.
 assert(at(natives, 3, 300 + 120, 200 + 30 + 45, &x, &y) == 2 && x == 120 && y == 45);
 // Over a's bar: a, above its webview.
 assert(at(natives, 3, 50, 10, &x, &y) == 1 && x == 50 && y == -20);
 // Over the root window, between the two: none.
 assert(at(natives, 3, 250, 180, &x, &y) == -1);
 // Over b, which is not among the natives: none.
 assert(at(natives, 2, 300 + 120, 200 + 75, &x, &y) == -1);
 // Over where b was, once hidden: none.
 gtk_widget_hide(b);
 settle();
 assert(at(natives, 3, 300 + 120, 200 + 75, &x, &y) == -1);
 gtk_widget_destroy(a);
 gtk_widget_destroy(b);
 puts("ok");
 return 0;
}
