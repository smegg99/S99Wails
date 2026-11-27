// shell/windows/grab_gtk3.h
// A drag seen from its source window: a tab drag on Wayland, a carry on X11 or Wayland. While the button that
// pressed is held, the pointer stays grabbed by the pressed surface (the compositor's or the X server's implicit
// grab), and GTK hands every motion and the release to the webview that took the press, inside the window or not,
// in that webview's coordinates. The handlers only pass each event on to Go (classify in servicedrag.go decides),
// run before WebKit's class handlers and let every event through to the page.
#include <gtk/gtk.h>
#ifdef GDK_WINDOWING_WAYLAND
#include <gdk/gdkwayland.h>
#endif
#include <X11/Xcursor/Xcursor.h>
#include <math.h>
#include <stdint.h>
#include <string.h>

extern void s99wailsGrab(uintptr_t handle, int type, int button, int held, double x, double y, int width, int height);

// carry is set for a carry, clear for a tab drag. cursor is the dragged tab's picture while it rides the pointer
// (s99GrabPicture). released is set once the button is up, by its release or by the compositor keeping it.
typedef struct {
 GtkWidget *view;
 uintptr_t handle;
 gulong event, destroy;
 GdkCursor *cursor;
 int carry, released;
} S99Grab;

static void s99GrabUnpicture(S99Grab *grab);

// s99GrabEndPress hands WebKit the release the compositor kept (it moved the pointer away while the button was held):
// WebKit still counts the button as held otherwise and takes the next press for a move, so the next tab drag never
// starts. The release lies outside the webview, as a real release outside the window does: WebKit sends it to the
// page root, not to the pressed tab.
static void s99GrabEndPress(S99Grab *grab, guint32 time) {
 GdkWindow *window = gtk_widget_get_window(grab->view);
 if (!window) return;
 GdkDevice *pointer = gdk_seat_get_pointer(gdk_display_get_default_seat(gdk_window_get_display(window)));
 GdkEvent *release = gdk_event_new(GDK_BUTTON_RELEASE);
 release->button.window = g_object_ref(window);
 release->button.send_event = TRUE;
 release->button.time = time;
 release->button.x = -1;
 release->button.y = -1;
 release->button.state = GDK_BUTTON1_MASK;
 release->button.button = 1;
 gdk_event_set_device(release, pointer);
 gdk_event_set_source_device(release, pointer);
 gdk_event_put(release);
 gdk_event_free(release);
}

static GtkWidget *s99GrabView(GtkWidget *widget) {
 GType type = g_type_from_name("WebKitWebView");
 if (!widget) return NULL;
 if (type && G_TYPE_CHECK_INSTANCE_TYPE(widget, type)) return widget;
 if (!GTK_IS_CONTAINER(widget)) return NULL;
 GtkWidget *found = NULL;
 GList *children = gtk_container_get_children(GTK_CONTAINER(widget));
 for (GList *l = children; l && !found; l = l->next) found = s99GrabView(GTK_WIDGET(l->data));
 g_list_free(children);
 return found;
}

static gboolean s99GrabEvent(GtkWidget *view, GdkEvent *event, gpointer data) {
 S99Grab *grab = data;
 guint button = 0;
 GdkModifierType state = 0;
 gdouble x = 0, y = 0;
 gdk_event_get_button(event, &button);
 gdk_event_get_state(event, &state);
 gdk_event_get_coords(event, &x, &y);
 int held = (state & GDK_BUTTON1_MASK) != 0;
 // The picture leaves the pointer with the release, before Go has decided where the tab goes.
 if (event->type == GDK_BUTTON_RELEASE && button == 1 && !grab->released) {
  grab->released = 1;
  s99GrabUnpicture(grab);
 }
 // GTK clears the button only when the compositor moved the pointer away while it was held (classify in Go).
 // A carry's page decides its own drop on pointerup, so a release it never made could land the item: carries leave
 // WebKit's button state as it is.
 int kept = event->type == GDK_GRAB_BROKEN ||
            (!held && (event->type == GDK_MOTION_NOTIFY || event->type == GDK_ENTER_NOTIFY || event->type == GDK_LEAVE_NOTIFY));
 if (kept && !grab->released) {
  grab->released = 1;
  s99GrabUnpicture(grab);
  if (!grab->carry) s99GrabEndPress(grab, gdk_event_get_time(event));
 }
 s99wailsGrab(grab->handle, event->type, button, held, x, y,
              gtk_widget_get_allocated_width(view), gtk_widget_get_allocated_height(view));
 return FALSE;
}

// The webview going away takes its handlers with it; this is the last report Go gets.
static void s99GrabDestroy(GtkWidget *view, gpointer data) {
 S99Grab *grab = data;
 s99wailsGrab(grab->handle, GDK_DESTROY, 0, 0, 0, 0, 0, 0);
}

// s99GrabStart watches the press in native's webview while the primary button is still held there, for a tab drag
// on Wayland only, for a carry on X11 too (X11 tab drags have their own follower); NULL leaves the drag to the page
// (a touch drag holds no button).
static S99Grab *s99GrabStart(void *native, uintptr_t handle, int carry) {
 if (!native || !GTK_IS_WINDOW(native)) return NULL;
 GdkDisplay *display = gtk_widget_get_display(GTK_WIDGET(native));
#ifdef GDK_WINDOWING_WAYLAND
 if (!carry && !GDK_IS_WAYLAND_DISPLAY(display)) return NULL;
#else
 if (!carry) return NULL;
#endif
 GtkWidget *view = s99GrabView(GTK_WIDGET(native));
 GdkWindow *window = view ? gtk_widget_get_window(view) : NULL;
 if (!window) return NULL;
 GdkModifierType mask = 0;
 gdk_window_get_device_position(window, gdk_seat_get_pointer(gdk_display_get_default_seat(display)), NULL, NULL, &mask);
 if (!(mask & GDK_BUTTON1_MASK)) return NULL;
 S99Grab *grab = g_new0(S99Grab, 1);
 grab->view = g_object_ref(view);
 grab->handle = handle;
 grab->carry = carry;
 // "event" comes before each event's own signal and WebKit's class handler.
 grab->event = g_signal_connect(view, "event", G_CALLBACK(s99GrabEvent), grab);
 grab->destroy = g_signal_connect(view, "destroy", G_CALLBACK(s99GrabDestroy), grab);
 return grab;
}

// s99GrabArrow is the cursor theme's arrow, as GTK names the theme, asked at scale device pixels per logical pixel:
// its pixels, the logical size of one pixel in *unit and the hot spot in logical pixels; NULL when the theme has
// none. GTK on Wayland gives no picture of a theme cursor, so the arrow comes from the theme's files (libXcursor).
static cairo_surface_t *s99GrabArrow(GtkWidget *view, int scale, double *unit, double *hx, double *hy) {
 gchar *theme = NULL;
 gint size = 0;
 g_object_get(gtk_widget_get_settings(view), "gtk-cursor-theme-name", &theme, "gtk-cursor-theme-size", &size, NULL);
 if (size <= 0) size = 24;
 XcursorImage *image = XcursorLibraryLoadImage("default", theme ? theme : "default", size * scale);
 if (!image) image = XcursorLibraryLoadImage("left_ptr", theme ? theme : "default", size * scale);
 g_free(theme);
 if (!image) return NULL;
 cairo_surface_t *arrow = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, image->width, image->height);
 if (cairo_surface_status(arrow) != CAIRO_STATUS_SUCCESS || !image->size) {
  cairo_surface_destroy(arrow);
  XcursorImageDestroy(image);
  return NULL;
 }
 // Xcursor pixels are premultiplied ARGB words, as cairo's ARGB32.
 unsigned char *data = cairo_image_surface_get_data(arrow);
 int stride = cairo_image_surface_get_stride(arrow);
 for (XcursorDim row = 0; row < image->height; row++)
  memcpy(data + row * stride, image->pixels + row * image->width, image->width * sizeof(XcursorPixel));
 cairo_surface_mark_dirty(arrow);
 // The theme may lack the size asked for: its nominal size maps to GTK's.
 *unit = (double)size / image->size;
 *hx = image->xhot * *unit;
 *hy = image->yhot * *unit;
 XcursorImageDestroy(image);
 return arrow;
}

// s99GrabCanvas draws the page's PNG of the dragged tab, at scale device pixels per logical pixel and held at x, y
// logical pixels, with the theme's arrow on top, its hot spot on the held point. It returns the picture at scale
// with the held point at *hotX, *hotY logical pixels from its top left, or NULL when the PNG cannot be read.
static cairo_surface_t *s99GrabCanvas(GtkWidget *view, const void *png, int length, int scale, int x, int y,
                                      double *hotX, double *hotY) {
 if (scale < 1) scale = 1;
 GdkPixbufLoader *loader = gdk_pixbuf_loader_new_with_type("png", NULL);
 if (!loader) return NULL;
 GdkPixbuf *pixbuf = NULL;
 if (gdk_pixbuf_loader_write(loader, png, length, NULL) && gdk_pixbuf_loader_close(loader, NULL))
  pixbuf = gdk_pixbuf_loader_get_pixbuf(loader);
 if (!pixbuf) {
  g_object_unref(loader);
  return NULL;
 }
 cairo_surface_t *chip = gdk_cairo_surface_create_from_pixbuf(pixbuf, scale, NULL);
 double chipW = gdk_pixbuf_get_width(pixbuf) / (double)scale, chipH = gdk_pixbuf_get_height(pixbuf) / (double)scale;
 g_object_unref(loader);
 double unit = 1, hx = 0, hy = 0, arrowW = 0, arrowH = 0;
 cairo_surface_t *arrow = s99GrabArrow(view, scale, &unit, &hx, &hy);
 if (arrow) {
  arrowW = cairo_image_surface_get_width(arrow) * unit;
  arrowH = cairo_image_surface_get_height(arrow) * unit;
 }
 double ax = x - hx, ay = y - hy;
 double left = fmin(0, ax), top = fmin(0, ay);
 int width = (int)ceil(fmax(chipW, ax + arrowW) - left), height = (int)ceil(fmax(chipH, ay + arrowH) - top);
 cairo_surface_t *canvas = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, width * scale, height * scale);
 if (cairo_surface_status(canvas) != CAIRO_STATUS_SUCCESS) {
  cairo_surface_destroy(canvas);
  canvas = NULL;
 } else {
  cairo_surface_set_device_scale(canvas, scale, scale);
  cairo_t *cr = cairo_create(canvas);
  cairo_translate(cr, -left, -top);
  cairo_set_source_surface(cr, chip, 0, 0);
  cairo_paint(cr);
  if (arrow) {
   cairo_translate(cr, ax, ay);
   cairo_scale(cr, unit, unit);
   cairo_set_source_surface(cr, arrow, 0, 0);
   cairo_paint(cr);
  }
  cairo_destroy(cr);
  *hotX = x - left;
  *hotY = y - top;
 }
 if (arrow) cairo_surface_destroy(arrow);
 cairo_surface_destroy(chip);
 return canvas;
}

// s99GrabSeatCursor sets cursor (NULL: GDK's default) on the root window, which hands it to the compositor at once
// (GDK updates the cursor only for a pointer over the window, and during the grab the pointer is often outside it),
// then on the webview's GDK window, where it outranks the cursor WebKit sets there. In that order a reset over the
// webview ends on WebKit's own cursor, elsewhere on GDK's default arrow.
static void s99GrabSeatCursor(S99Grab *grab, GdkCursor *cursor) {
 GdkDisplay *display = gtk_widget_get_display(grab->view);
 GdkDevice *pointer = gdk_seat_get_pointer(gdk_display_get_default_seat(display));
 if (!pointer) return;
 gdk_window_set_device_cursor(gdk_screen_get_root_window(gdk_display_get_default_screen(display)), pointer, cursor);
 GdkWindow *window = gtk_widget_get_window(grab->view);
 if (window) gdk_window_set_device_cursor(window, pointer, cursor);
}

static int s99GrabWayland(GtkWidget *widget) {
#ifdef GDK_WINDOWING_WAYLAND
 return GDK_IS_WAYLAND_DISPLAY(gtk_widget_get_display(widget));
#else
 return 0;
#endif
}

// s99GrabPicture makes the dragged tab's picture (s99GrabCanvas) the pointer's cursor until the release. Wayland lets
// no window draw outside itself (KWin clips a subsurface to its window), but the compositor draws the cursor of the
// window holding the pointer everywhere, over other windows and screens. 0 when this is not Wayland, the button is
// already up or the PNG cannot be read.
static int s99GrabPicture(S99Grab *grab, const void *png, int length, int scale, int x, int y) {
 if (grab->released || !s99GrabWayland(grab->view)) return 0;
 double hotX = 0, hotY = 0;
 cairo_surface_t *canvas = s99GrabCanvas(grab->view, png, length, scale, x, y, &hotX, &hotY);
 if (!canvas) return 0;
 GdkCursor *cursor = gdk_cursor_new_from_surface(gtk_widget_get_display(grab->view), canvas, hotX, hotY);
 cairo_surface_destroy(canvas);
 if (!cursor) return 0;
 s99GrabSeatCursor(grab, cursor);
 if (grab->cursor) g_object_unref(grab->cursor);
 grab->cursor = cursor;
 return 1;
}

// s99GrabUnpicture gives the pointer its own cursor back.
static void s99GrabUnpicture(S99Grab *grab) {
 if (!grab->cursor) return;
 s99GrabSeatCursor(grab, NULL);
 g_object_unref(grab->cursor);
 grab->cursor = NULL;
}

// s99GrabStop ends the watch; a destroyed webview has already dropped its handlers.
static void s99GrabStop(S99Grab *grab) {
 s99GrabUnpicture(grab);
 gulong ids[] = {grab->event, grab->destroy};
 for (int i = 0; i < 2; i++)
  if (g_signal_handler_is_connected(grab->view, ids[i])) g_signal_handler_disconnect(grab->view, ids[i]);
 g_object_unref(grab->view);
 g_free(grab);
}
