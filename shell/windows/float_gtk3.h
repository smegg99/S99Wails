// shell/windows/float_gtk3.h
// The dragged tab's picture outside its window on X11: an input-less popup that follows the pointer.
#include <gtk/gtk.h>

static GtkWidget *s99Chip, *s99Float;
static int s99ChipX, s99ChipY;

// s99FloatImage takes the page's PNG of the dragged tab at scale, held at x, y logical pixels.
static int s99FloatImage(const void *png, int length, int scale, int x, int y) {
 GdkPixbufLoader *loader = gdk_pixbuf_loader_new_with_type("png", NULL);
 if (!loader) return 0;
 if (!gdk_pixbuf_loader_write(loader, png, length, NULL) || !gdk_pixbuf_loader_close(loader, NULL)) {
  g_object_unref(loader);
  return 0;
 }
 cairo_surface_t *surface = gdk_cairo_surface_create_from_pixbuf(gdk_pixbuf_loader_get_pixbuf(loader), scale > 0 ? scale : 1, NULL);
 g_object_unref(loader);
 GtkWidget *image = gtk_image_new_from_surface(surface);
 cairo_surface_destroy(surface);
 g_object_ref_sink(image);
 gtk_widget_show(image);
 if (s99Chip) g_object_unref(s99Chip);
 s99Chip = image;
 s99ChipX = x;
 s99ChipY = y;
 return 1;
}

static gboolean s99FloatDraw(GtkWidget *w, cairo_t *cr, gpointer data) {
 cairo_save(cr);
 cairo_set_operator(cr, CAIRO_OPERATOR_SOURCE);
 cairo_set_source_rgba(cr, 0, 0, 0, 0);
 cairo_paint(cr);
 cairo_restore(cr);
 return FALSE;
}

// s99FloatAt shows the picture at x, y in screen coordinates, or hides it.
// The input shape is set after showing: GTK resets one set before.
static void s99FloatAt(int show, int x, int y) {
 if (!show || !s99Chip) {
  if (s99Float) gtk_widget_hide(s99Float);
  return;
 }
 if (!s99Float) {
  s99Float = gtk_window_new(GTK_WINDOW_POPUP);
  gtk_window_set_type_hint(GTK_WINDOW(s99Float), GDK_WINDOW_TYPE_HINT_DND);
  GdkScreen *screen = gtk_widget_get_screen(s99Float);
  GdkVisual *visual = gdk_screen_get_rgba_visual(screen);
  if (visual && gdk_screen_is_composited(screen)) {
   gtk_widget_set_visual(s99Float, visual);
   gtk_widget_set_app_paintable(s99Float, TRUE);
   g_signal_connect(s99Float, "draw", G_CALLBACK(s99FloatDraw), NULL);
  }
  gtk_widget_realize(s99Float);
 }
 GtkWidget *child = gtk_bin_get_child(GTK_BIN(s99Float));
 if (child != s99Chip) {
  if (child) gtk_container_remove(GTK_CONTAINER(s99Float), child);
  gtk_container_add(GTK_CONTAINER(s99Float), s99Chip);
  gtk_window_resize(GTK_WINDOW(s99Float), 1, 1);
 }
 gtk_window_move(GTK_WINDOW(s99Float), x - s99ChipX, y - s99ChipY);
 if (!gtk_widget_get_visible(s99Float)) {
  gtk_widget_show(s99Float);
  cairo_region_t *none = cairo_region_create();
  gtk_widget_input_shape_combine_region(s99Float, none);
  cairo_region_destroy(none);
 }
}

// s99FloatClear drops the picture once the drag is over.
static void s99FloatClear(void) {
 if (s99Float) {
  gtk_widget_destroy(s99Float);
  s99Float = NULL;
 }
 if (s99Chip) {
  g_object_unref(s99Chip);
  s99Chip = NULL;
 }
}
