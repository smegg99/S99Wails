// shell/windows/testdata/grab.c
// On X11: the dragged tab's picture with the cursor theme's arrow (s99GrabCanvas), and the release a tab drag hands
// WebKit when GTK shows the button up without one (s99GrabEvent, s99GrabEndPress).
#include "../grab_gtk3.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>

static int reports;
void s99wailsGrab(uintptr_t handle, int type, int button, int held, double x, double y, int width, int height) {
 reports++;
}

// A stand-in for WebKit's webview: a widget with its own GdkWindow.
typedef GtkEventBox WebKitWebView;
typedef GtkEventBoxClass WebKitWebViewClass;
G_DEFINE_TYPE(WebKitWebView, webkit_web_view, GTK_TYPE_EVENT_BOX)
static void webkit_web_view_class_init(WebKitWebViewClass *class) {}
static void webkit_web_view_init(WebKitWebView *view) { gtk_event_box_set_visible_window(GTK_EVENT_BOX(view), TRUE); }

static void settle(void) {
 gdk_display_sync(gdk_display_get_default());
 while (gtk_events_pending()) gtk_main_iteration();
}

static GByteArray *png;
static cairo_status_t keep(void *closure, const unsigned char *data, unsigned int length) {
 g_byte_array_append(png, data, length);
 return CAIRO_STATUS_SUCCESS;
}

// The page's PNG of a tab: 40 x 20 logical pixels of opaque red at scale 2.
static void chip(void) {
 cairo_surface_t *s = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, 80, 40);
 cairo_t *cr = cairo_create(s);
 cairo_set_source_rgb(cr, 1, 0, 0);
 cairo_paint(cr);
 cairo_destroy(cr);
 png = g_byte_array_new();
 assert(cairo_surface_write_to_png_stream(s, keep, NULL) == CAIRO_STATUS_SUCCESS);
 cairo_surface_destroy(s);
}

// A cursor theme "s99test" under dir: one 12 x 12 opaque blue arrow of nominal size 48, hot spot 2, 2.
static void theme(const char *dir) {
 char path[512];
 snprintf(path, sizeof path, "%s/s99test/cursors", dir);
 assert(g_mkdir_with_parents(path, 0700) == 0);
 XcursorImages *images = XcursorImagesCreate(1);
 XcursorImage *image = XcursorImageCreate(12, 12);
 image->size = 48;
 image->xhot = image->yhot = 2;
 for (int i = 0; i < 12 * 12; i++) image->pixels[i] = 0xff0000ff;
 images->images[images->nimage++] = image;
 snprintf(path, sizeof path, "%s/s99test/cursors/default", dir);
 assert(XcursorFilenameSaveImages(path, images));
 XcursorImagesDestroy(images);
}

// pixel is the canvas's ARGB word at logical x, y.
static uint32_t pixel(cairo_surface_t *canvas, double x, double y) {
 double sx = 1, sy = 1;
 cairo_surface_get_device_scale(canvas, &sx, &sy);
 cairo_surface_flush(canvas);
 unsigned char *data = cairo_image_surface_get_data(canvas);
 return *(uint32_t *)(data + (int)(y * sy) * cairo_image_surface_get_stride(canvas) + (int)(x * sx) * 4);
}

static int released, releasedX, releasedY;
static GdkDevice *releasedBy;
static gboolean release(GtkWidget *view, GdkEventButton *event, gpointer data) {
 released += event->button;
 releasedX = (int)event->x;
 releasedY = (int)event->y;
 releasedBy = gdk_event_get_device((GdkEvent *)event);
 return FALSE;
}

// leave feeds the view a crossing as GTK shows a compositor taking the pointer: the button no longer held.
static void leave(GtkWidget *view, S99Grab *grab) {
 GdkEvent *event = gdk_event_new(GDK_LEAVE_NOTIFY);
 event->crossing.window = g_object_ref(gtk_widget_get_window(view));
 event->crossing.state = 0;
 gdk_event_set_device(event, gdk_seat_get_pointer(gdk_display_get_default_seat(gdk_display_get_default())));
 s99GrabEvent(view, event, grab);
 gdk_event_free(event);
 settle();
}

int main(int argc, char **argv) {
 // The test's own runtime directory (runNative), which Go removes. Xcursor reads its theme path once, so it is set
 // before any theme is looked up.
 const char *dir = getenv("XDG_RUNTIME_DIR");
 assert(dir && *dir);
 setenv("XCURSOR_PATH", dir, 1);
 theme(dir);
 gtk_init(&argc, &argv);
 chip();
 GtkWidget *window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
 GtkWidget *view = g_object_new(webkit_web_view_get_type(), NULL);
 gtk_widget_add_events(view, GDK_BUTTON_RELEASE_MASK);
 g_signal_connect(view, "button-release-event", G_CALLBACK(release), NULL);
 gtk_container_add(GTK_CONTAINER(window), view);
 gtk_window_set_default_size(GTK_WINDOW(window), 200, 150);
 gtk_widget_show_all(window);
 settle();
 GtkSettings *settings = gtk_widget_get_settings(view);
 double hx = 0, hy = 0;

 // The arrow (6 x 6 logical pixels, hot spot 1, 1) lies inside the chip, its hot spot on the held point 16, 10.
 g_object_set(settings, "gtk-cursor-theme-name", "s99test", "gtk-cursor-theme-size", 24, NULL);
 cairo_surface_t *canvas = s99GrabCanvas(view, png->data, png->len, 2, 16, 10, &hx, &hy);
 assert(canvas && cairo_image_surface_get_width(canvas) == 80 && cairo_image_surface_get_height(canvas) == 40);
 assert(hx == 16 && hy == 10);
 assert(pixel(canvas, 16, 10) == 0xff0000ff && pixel(canvas, 20, 14) == 0xff0000ff);
 assert(pixel(canvas, 5, 5) == 0xffff0000 && pixel(canvas, 22, 10) == 0xffff0000);
 cairo_surface_destroy(canvas);

 // Held at the chip's corner, the arrow sticks out up and to the left: the canvas grows, the hot spot moves with it.
 canvas = s99GrabCanvas(view, png->data, png->len, 2, 0, 0, &hx, &hy);
 assert(canvas && cairo_image_surface_get_width(canvas) == 82 && cairo_image_surface_get_height(canvas) == 42);
 assert(hx == 1 && hy == 1 && pixel(canvas, 0, 0) == 0xff0000ff && pixel(canvas, 30, 15) == 0xffff0000);
 cairo_surface_destroy(canvas);

 // A theme without an arrow: the chip alone, held where the page held it.
 g_object_set(settings, "gtk-cursor-theme-name", "s99none", NULL);
 canvas = s99GrabCanvas(view, png->data, png->len, 2, 16, 10, &hx, &hy);
 assert(canvas && cairo_image_surface_get_width(canvas) == 80 && hx == 16 && hy == 10);
 assert(pixel(canvas, 16, 10) == 0xffff0000);
 cairo_surface_destroy(canvas);

 // Not a PNG: no picture.
 assert(!s99GrabCanvas(view, "not a png", 9, 2, 16, 10, &hx, &hy));

 // On X11 a picture never becomes the cursor.
 S99Grab tab = {.view = view};
 assert(!s99GrabPicture(&tab, png->data, png->len, 2, 16, 10) && !tab.cursor);

 // A tab drag whose button GTK shows up without a release: WebKit gets button 1 released outside the webview, from
 // the seat's pointer, once; Go still gets the crossing.
 leave(view, &tab);
 assert(tab.released && released == 1 && releasedX == -1 && releasedY == -1 && reports == 1);
 assert(releasedBy == gdk_seat_get_pointer(gdk_display_get_default_seat(gdk_display_get_default())));
 leave(view, &tab);
 assert(released == 1 && reports == 2);

 // A carry hands WebKit nothing: its page decides its own drop on pointerup.
 S99Grab carry = {.view = view, .carry = 1};
 leave(view, &carry);
 assert(carry.released && released == 1 && reports == 3);

 gtk_widget_destroy(window);
 g_byte_array_free(png, TRUE);
 puts("ok");
 return 0;
}
