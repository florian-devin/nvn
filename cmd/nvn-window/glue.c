//go:build cef

#define _GNU_SOURCE
#include "glue.h"

#include <dlfcn.h>
#include <sched.h>
#include <stdint.h>
#include <signal.h>
#include <ucontext.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/wait.h>
#include <unistd.h>

#include "include/capi/cef_app_capi.h"
#include "include/capi/cef_browser_capi.h"
#include "include/capi/cef_client_capi.h"
#include "include/capi/cef_context_menu_handler_capi.h"
#include "include/capi/cef_dialog_handler_capi.h"
#include "include/capi/cef_display_handler_capi.h"
#include "include/capi/cef_download_handler_capi.h"
#include "include/capi/cef_image_capi.h"
#include "include/capi/cef_jsdialog_handler_capi.h"
#include "include/capi/cef_keyboard_handler_capi.h"
#include "include/capi/cef_life_span_handler_capi.h"
#include "include/capi/cef_load_handler_capi.h"
#include "include/capi/cef_request_handler_capi.h"
#include "include/capi/cef_task_capi.h"
#include "include/capi/views/cef_browser_view_capi.h"
#include "include/capi/views/cef_display_capi.h"
#include "include/capi/views/cef_window_capi.h"
#include "include/cef_api_hash.h"
#include "include/cef_version.h"

#include "_cgo_export.h"

static nvn_config config;

// The UI's canvas colour (--bg-canvas in web/src/styles/tokens.css), ARGB.
#define NVN_BACKGROUND 0xFF0E1014u
static int closing;  // nvn_close_all was called: no "closed" event

// shut_mu guards shut: once cef_shutdown starts, nvn_close_all (called
// from the goroutine that reads stdin) must no longer call into CEF.
static pthread_mutex_t shut_mu = PTHREAD_MUTEX_INITIALIZER;
static int shut;


// --- reference counting -------------------------------------------------
// The handlers are singletons that live as long as the process; the
// window delegates are allocated per window and kept. Their reference
// counts are not kept: nothing of ours is freed.
//
// CEF's objects follow the C API rules: a callback owns one reference to
// each CEF object among its arguments and releases it; a function that
// returns a CEF object gives one reference to the caller; and passing a
// CEF object as an argument to a CEF function hands one reference over,
// so the caller adds one first when it keeps using the object.

#define NVN_REFCOUNTED(type)                                              \
  static void CEF_CALLBACK type##_add_ref(cef_base_ref_counted_t* self) { \
    (void)self;                                                           \
  }                                                                       \
  static int CEF_CALLBACK type##_release(cef_base_ref_counted_t* self) {  \
    (void)self;                                                           \
    return 0;                                                             \
  }                                                                       \
  static int CEF_CALLBACK type##_has_one_ref(cef_base_ref_counted_t* s) { \
    (void)s;                                                              \
    return 0;                                                             \
  }                                                                       \
  static int CEF_CALLBACK type##_has_refs(cef_base_ref_counted_t* s) {    \
    (void)s;                                                              \
    return 1;                                                             \
  }

#define NVN_INIT_BASE(base, type, size_of)      \
  do {                                          \
    (base).size = (size_of);                    \
    (base).add_ref = type##_add_ref;            \
    (base).release = type##_release;            \
    (base).has_one_ref = type##_has_one_ref;    \
    (base).has_at_least_one_ref = type##_has_refs; \
  } while (0)

NVN_REFCOUNTED(obj)

static void add_ref(void* p) {
  if (p) {
    cef_base_ref_counted_t* b = (cef_base_ref_counted_t*)p;
    b->add_ref(b);
  }
}

static void release(void* p) {
  if (p) {
    cef_base_ref_counted_t* b = (cef_base_ref_counted_t*)p;
    b->release(b);
  }
}

// --- strings ------------------------------------------------------------

static void set_str(cef_string_t* s, const char* v) {
  cef_string_from_utf8(v, strlen(v), s);
}

// to_utf8 returns a malloc'ed UTF-8 copy ("" for NULL).
static char* to_utf8(const cef_string_t* s) {
  if (!s || !s->str) return strdup("");
  cef_string_utf8_t out = {0};
  cef_string_utf16_to_utf8(s->str, s->length, &out);
  char* r = strndup(out.str ? out.str : "", out.length);
  cef_string_utf8_clear(&out);
  return r;
}

static char* userfree_to_utf8(cef_string_userfree_t s) {
  char* r = to_utf8(s);
  if (s) cef_string_userfree_free(s);
  return r;
}

// --- browsers -----------------------------------------------------------

#define MAX_BROWSERS 64
static cef_browser_t* browsers[MAX_BROWSERS];
static int browser_count;
static int ready_sent;

static int pending_windows;  // created, on_after_created not yet called
static int force_closing;    // nvn_close_all(1) ran: close new browsers too

static void add_browser(cef_browser_t* b) {
  cef_browser_host_t* host = b->get_host(b);
  if (browser_count >= MAX_BROWSERS) {
    // Not tracked, so not kept: a window we could not close at exit.
    goRefused("window beyond the limit of 64", "");
    host->close_browser(host, 1);
  } else {
    b->base.add_ref(&b->base);
    browsers[browser_count++] = b;
    if (force_closing) host->close_browser(host, 1);
  }
  release(host);
}

// all_closed quits the message loop once no browser is open or being
// created.
static void quit_if_all_closed(void) {
  if (browser_count == 0 && pending_windows == 0) cef_quit_message_loop();
}

static void remove_browser(cef_browser_t* b) {
  for (int i = 0; i < browser_count; i++) {
    add_ref(b);  // handed over to is_same
    if (browsers[i]->is_same(browsers[i], b)) {
      release(browsers[i]);
      browsers[i] = browsers[--browser_count];
      return;
    }
  }
}

// window_of returns the window of a browser (a new reference), or NULL;
// the caller keeps its reference to the browser.
static cef_window_t* window_of(cef_browser_t* browser) {
  add_ref(browser);  // handed over below
  cef_browser_view_t* bv = cef_browser_view_get_for_browser(browser);
  if (!bv) return NULL;
  cef_window_t* w = bv->base.get_window(&bv->base);
  release(bv);
  return w;
}

static void close_window_of(cef_browser_t* browser) {
  cef_window_t* w = window_of(browser);
  if (w) {
    w->close(w);
    release(w);
    return;
  }
  // A browser without a Views window: the developer tools.
  cef_browser_host_t* host = browser->get_host(browser);
  host->close_browser(host, 0);
  release(host);
}

static void create_window(const char* url);
static cef_client_t client;

// --- life span ------------------------------------------------------------

static cef_life_span_handler_t life_span;

static int CEF_CALLBACK on_before_popup(
    cef_life_span_handler_t* self, cef_browser_t* browser, cef_frame_t* frame,
    int popup_id, const cef_string_t* target_url,
    const cef_string_t* target_frame_name,
    cef_window_open_disposition_t target_disposition, int user_gesture,
    const cef_popup_features_t* popupFeatures, cef_window_info_t* windowInfo,
    cef_client_t** client, cef_browser_settings_t* settings,
    cef_dictionary_value_t** extra_info, int* no_javascript_access) {
  (void)self; (void)browser; (void)frame; (void)popup_id;
  (void)target_frame_name; (void)target_disposition; (void)user_gesture;
  (void)popupFeatures; (void)windowInfo; (void)client; (void)settings;
  (void)extra_info; (void)no_javascript_access;
  // A same-origin target="_blank" link opens a window of our own with the
  // same request context (cookies); every other pop-up is refused
  // (REQ-CLI-016). The pop-up itself is always cancelled.
  char* url = to_utf8(target_url);
  if (goAllow(url, 1)) create_window(url);
  free(url);
  release(browser);
  release(frame);
  return 1;
}

static void CEF_CALLBACK on_after_created(cef_life_span_handler_t* self,
                                          cef_browser_t* browser) {
  (void)self;
  // Our windows hold a browser view; the developer tools' browser has
  // none and was not counted in pending_windows.
  add_ref(browser);  // handed over below
  cef_browser_view_t* bv = cef_browser_view_get_for_browser(browser);
  if (bv) {
    release(bv);
    if (pending_windows > 0) pending_windows--;
  }
  add_browser(browser);
  release(browser);
}

static int CEF_CALLBACK do_close(cef_life_span_handler_t* self,
                                 cef_browser_t* browser) {
  (void)self;
  release(browser);
  return 0;  // let the window close
}

static void CEF_CALLBACK on_before_close(cef_life_span_handler_t* self,
                                         cef_browser_t* browser) {
  (void)self;
  remove_browser(browser);
  release(browser);
  if (browser_count == 0 && pending_windows == 0) {
    if (!closing) goClosed();
    cef_quit_message_loop();
  }
}

// --- load -----------------------------------------------------------------

static cef_load_handler_t load;

static void CEF_CALLBACK on_load_end(cef_load_handler_t* self,
                                     cef_browser_t* browser, cef_frame_t* frame,
                                     int status) {
  (void)self;
  int main_frame = frame->is_main(frame);
  char* url = userfree_to_utf8(frame->get_url(frame));
  release(frame);
  release(browser);
  if (main_frame && !ready_sent) {
    if (status >= 400) {
      // An error page (a refused token, a server error) is no start.
      char text[64];
      snprintf(text, sizeof(text), "HTTP status %d", status);
      goLoadError(text, url, 0);
    } else {
      ready_sent = 1;
      goReady();
    }
  }
  free(url);
}

static void CEF_CALLBACK on_load_error(cef_load_handler_t* self,
                                       cef_browser_t* browser,
                                       cef_frame_t* frame,
                                       cef_errorcode_t code,
                                       const cef_string_t* text,
                                       const cef_string_t* failed_url) {
  (void)self;
  int main_frame = frame->is_main(frame);
  release(frame);
  release(browser);
  if (code == ERR_ABORTED || !main_frame) return;
  char* t = to_utf8(text);
  char* u = to_utf8(failed_url);
  goLoadError(t, u, ready_sent);
  free(t);
  free(u);
}

// --- requests: navigation policy, renderer crashes --------------------------

static cef_request_handler_t request;

static int CEF_CALLBACK on_before_browse(cef_request_handler_t* self,
                                         cef_browser_t* browser,
                                         cef_frame_t* frame,
                                         cef_request_t* req, int user_gesture,
                                         int is_redirect) {
  (void)self; (void)browser; (void)frame; (void)user_gesture; (void)is_redirect;
  char* url = userfree_to_utf8(req->get_url(req));
  release(req);
  release(frame);
  release(browser);
  int allow = goAllow(url, 0);
  free(url);
  return allow ? 0 : 1;  // 1 cancels the navigation
}

static int CEF_CALLBACK on_open_urlfrom_tab(
    cef_request_handler_t* self, cef_browser_t* browser, cef_frame_t* frame,
    const cef_string_t* target_url,
    cef_window_open_disposition_t target_disposition, int user_gesture) {
  (void)self; (void)browser; (void)frame; (void)target_disposition;
  (void)user_gesture;
  release(frame);
  release(browser);
  char* url = to_utf8(target_url);
  if (goAllow(url, 1)) create_window(url);
  free(url);
  return 1;
}

static void CEF_CALLBACK on_render_process_terminated(
    cef_request_handler_t* self, cef_browser_t* browser,
    cef_termination_status_t status, int error_code,
    const cef_string_t* error_string) {
  (void)self; (void)status; (void)error_code;
  char* e = to_utf8(error_string);
  goRendererGone(e, ready_sent);
  free(e);
  if (ready_sent) {
    // A page with a Reload button instead of exiting.
    cef_frame_t* f = browser->get_main_frame(browser);
    if (f) {
      cef_string_t u = {0};
      set_str(&u, config.crash_page);
      f->load_url(f, &u);
      cef_string_clear(&u);
      release(f);
    }
  }
  release(browser);
}

// --- display ----------------------------------------------------------------

static cef_display_handler_t display;

static void CEF_CALLBACK on_title_change(cef_display_handler_t* self,
                                         cef_browser_t* browser,
                                         const cef_string_t* title) {
  (void)self;
  cef_window_t* w = window_of(browser);
  if (w) {
    w->set_title(w, title);
    release(w);
  }
  release(browser);
}

// --- keyboard ----------------------------------------------------------------

static cef_keyboard_handler_t keyboard;

enum {
  VK_0 = 0x30, VK_Q = 0x51, VK_R = 0x52, VK_W = 0x57, VK_I = 0x49,
  VK_F5 = 0x74, VK_ADD = 0x6B, VK_SUBTRACT = 0x6D, VK_NUMPAD0 = 0x60,
  VK_OEM_PLUS = 0xBB, VK_OEM_MINUS = 0xBD,
};

static int CEF_CALLBACK on_pre_key_event(cef_keyboard_handler_t* self,
                                         cef_browser_t* browser,
                                         const cef_key_event_t* e,
                                         cef_event_handle_t os_event,
                                         int* is_keyboard_shortcut) {
  (void)self; (void)os_event; (void)is_keyboard_shortcut;
  if (e->type != KEYEVENT_RAWKEYDOWN) return 0;
  int ctrl = (e->modifiers & EVENTFLAG_CONTROL_DOWN) != 0;
  int shift = (e->modifiers & EVENTFLAG_SHIFT_DOWN) != 0;
  int k = e->windows_key_code;
  cef_browser_host_t* host = browser->get_host(browser);
  int handled = 1;
  if (ctrl && k == VK_W) {
    close_window_of(browser);
  } else if (ctrl && k == VK_Q) {
    nvn_close_all(0);
  } else if (k == VK_F5 || (ctrl && k == VK_R)) {
    browser->reload(browser);
  } else if (ctrl && (k == VK_OEM_PLUS || k == VK_ADD)) {
    host->set_zoom_level(host, host->get_zoom_level(host) + 0.5);
  } else if (ctrl && (k == VK_OEM_MINUS || k == VK_SUBTRACT)) {
    host->set_zoom_level(host, host->get_zoom_level(host) - 0.5);
  } else if (ctrl && (k == VK_0 || k == VK_NUMPAD0)) {
    host->set_zoom_level(host, 0.0);
  } else if (config.devtools && ctrl && shift && k == VK_I) {
    cef_window_info_t wi = {0};
    wi.size = sizeof(wi);
    wi.runtime_style = CEF_RUNTIME_STYLE_ALLOY;
    cef_browser_settings_t bs = {0};
    bs.size = sizeof(bs);
    // Our client, so that the developer tools' browser is tracked and
    // closed with the windows.
    host->show_dev_tools(host, &wi, &client, &bs, NULL);
  } else {
    handled = 0;
  }
  release(host);
  release(browser);
  return handled;
}

// --- context menu: editing entries only ----------------------------------------

static cef_context_menu_handler_t context_menu;

static void CEF_CALLBACK on_before_context_menu(
    cef_context_menu_handler_t* self, cef_browser_t* browser,
    cef_frame_t* frame, cef_context_menu_params_t* params,
    cef_menu_model_t* model) {
  (void)self;
  release(browser);
  release(frame);
  release(params);
  for (int i = (int)model->get_count(model) - 1; i >= 0; i--) {
    int id = model->get_command_id_at(model, i);
    int keep = id == MENU_ID_UNDO || id == MENU_ID_REDO || id == MENU_ID_CUT ||
               id == MENU_ID_COPY || id == MENU_ID_PASTE ||
               id == MENU_ID_PASTE_MATCH_STYLE || id == MENU_ID_DELETE ||
               id == MENU_ID_SELECT_ALL;
    if (!keep && model->get_type_at(model, i) != MENUITEMTYPE_SEPARATOR) {
      model->remove_at(model, i);
    }
  }
  // Drop separators left at the ends or next to each other.
  for (int i = (int)model->get_count(model) - 1; i >= 0; i--) {
    if (model->get_type_at(model, i) != MENUITEMTYPE_SEPARATOR) continue;
    int n = (int)model->get_count(model);
    if (i == 0 || i == n - 1 ||
        model->get_type_at(model, i - 1) == MENUITEMTYPE_SEPARATOR) {
      model->remove_at(model, i);
    }
  }
  release(model);
}

// --- files: no chooser, no download (REQ-UI-023 safety net) ---------------------

static cef_dialog_handler_t dialog;

static int CEF_CALLBACK on_file_dialog(
    cef_dialog_handler_t* self, cef_browser_t* browser,
    cef_file_dialog_mode_t mode, const cef_string_t* title,
    const cef_string_t* default_file_path, cef_string_list_t accept_filters,
    cef_string_list_t accept_extensions, cef_string_list_t accept_descriptions,
    cef_file_dialog_callback_t* callback) {
  (void)self; (void)browser; (void)mode; (void)title; (void)default_file_path;
  (void)accept_filters; (void)accept_extensions; (void)accept_descriptions;
  goRefused("file chooser", "");
  callback->cancel(callback);
  release(callback);
  release(browser);
  return 1;
}

static cef_download_handler_t download;

static int CEF_CALLBACK can_download(cef_download_handler_t* self,
                                     cef_browser_t* browser,
                                     const cef_string_t* url,
                                     const cef_string_t* method) {
  (void)self; (void)browser; (void)method;
  char* u = to_utf8(url);
  goRefused("download", u);
  free(u);
  release(browser);
  return 0;
}

static int CEF_CALLBACK on_before_download(
    cef_download_handler_t* self, cef_browser_t* browser,
    cef_download_item_t* item, const cef_string_t* suggested_name,
    cef_before_download_callback_t* callback) {
  (void)self; (void)suggested_name;
  release(callback);
  release(item);
  release(browser);
  return 0;  // never reached: can_download refuses
}

// --- JavaScript dialogs ---------------------------------------------------------

static cef_jsdialog_handler_t jsdialog;

static int CEF_CALLBACK on_jsdialog(cef_jsdialog_handler_t* self,
                                    cef_browser_t* browser,
                                    const cef_string_t* origin_url,
                                    cef_jsdialog_type_t type,
                                    const cef_string_t* message,
                                    const cef_string_t* default_prompt,
                                    cef_jsdialog_callback_t* callback,
                                    int* suppress) {
  (void)self; (void)browser; (void)origin_url; (void)type; (void)message;
  (void)default_prompt; (void)callback;
  // nvn's UI uses no alert, confirm or prompt.
  release(callback);
  release(browser);
  *suppress = 1;
  return 0;
}

// --- client -----------------------------------------------------------------------

#define GETTER(name, type, var)                                         \
  static type* CEF_CALLBACK name(cef_client_t* self) {                  \
    (void)self;                                                         \
    return &var;                                                        \
  }
GETTER(get_life_span_handler, cef_life_span_handler_t, life_span)
GETTER(get_load_handler, cef_load_handler_t, load)
GETTER(get_request_handler, cef_request_handler_t, request)
GETTER(get_display_handler, cef_display_handler_t, display)
GETTER(get_keyboard_handler, cef_keyboard_handler_t, keyboard)
GETTER(get_context_menu_handler, cef_context_menu_handler_t, context_menu)
GETTER(get_dialog_handler, cef_dialog_handler_t, dialog)
GETTER(get_download_handler, cef_download_handler_t, download)
GETTER(get_jsdialog_handler, cef_jsdialog_handler_t, jsdialog)

static void init_handlers(void) {
  NVN_INIT_BASE(life_span.base, obj, sizeof(life_span));
  life_span.on_before_popup = on_before_popup;
  life_span.on_after_created = on_after_created;
  life_span.do_close = do_close;
  life_span.on_before_close = on_before_close;

  NVN_INIT_BASE(load.base, obj, sizeof(load));
  load.on_load_end = on_load_end;
  load.on_load_error = on_load_error;

  NVN_INIT_BASE(request.base, obj, sizeof(request));
  request.on_before_browse = on_before_browse;
  request.on_open_urlfrom_tab = on_open_urlfrom_tab;
  request.on_render_process_terminated = on_render_process_terminated;

  NVN_INIT_BASE(display.base, obj, sizeof(display));
  display.on_title_change = on_title_change;

  NVN_INIT_BASE(keyboard.base, obj, sizeof(keyboard));
  keyboard.on_pre_key_event = on_pre_key_event;

  NVN_INIT_BASE(context_menu.base, obj, sizeof(context_menu));
  context_menu.on_before_context_menu = on_before_context_menu;

  NVN_INIT_BASE(dialog.base, obj, sizeof(dialog));
  dialog.on_file_dialog = on_file_dialog;

  NVN_INIT_BASE(download.base, obj, sizeof(download));
  download.can_download = can_download;
  download.on_before_download = on_before_download;

  NVN_INIT_BASE(jsdialog.base, obj, sizeof(jsdialog));
  jsdialog.on_jsdialog = on_jsdialog;

  NVN_INIT_BASE(client.base, obj, sizeof(client));
  client.get_life_span_handler = get_life_span_handler;
  client.get_load_handler = get_load_handler;
  client.get_request_handler = get_request_handler;
  client.get_display_handler = get_display_handler;
  client.get_keyboard_handler = get_keyboard_handler;
  client.get_context_menu_handler = get_context_menu_handler;
  client.get_dialog_handler = get_dialog_handler;
  client.get_download_handler = get_download_handler;
  client.get_jsdialog_handler = get_jsdialog_handler;
}

// --- Views: one top-level window per browser ----------------------------------------

static cef_browser_view_delegate_t browser_view_delegate;

static cef_runtime_style_t CEF_CALLBACK browser_runtime_style(
    cef_browser_view_delegate_t* self) {
  (void)self;
  return CEF_RUNTIME_STYLE_ALLOY;
}

typedef struct {
  cef_window_delegate_t d;  // first: CEF sees a cef_window_delegate_t*
  cef_browser_view_t* view;
} window_delegate;

// --- window decoration: dark title bar, nvn icon -------------------------------
// The title bar and the border around the page are drawn by the window
// manager, not by Chromium. _GTK_THEME_VARIANT = "dark" asks for its dark
// variant (Mutter, Metacity, Marco, Muffin and other GTK-themed window
// managers honour it); Chromium sets it only when a GTK dark theme is in
// use, which nvn's hosts often lack. libxcb is one of the runtime's own
// libraries, already loaded by libcef: it is opened with dlopen so that
// building the helper needs no X11 headers.

typedef struct { unsigned int sequence; } nvn_xcb_cookie;
typedef struct {
  uint8_t response_type, pad0;
  uint16_t sequence;
  uint32_t length;
  uint32_t atom;
} nvn_xcb_atom_reply;

static uint32_t xcb_atom(void* c, void* lib, const char* name) {
  nvn_xcb_cookie (*intern)(void*, uint8_t, uint16_t, const char*) =
      dlsym(lib, "xcb_intern_atom");
  nvn_xcb_atom_reply* (*reply)(void*, nvn_xcb_cookie, void**) =
      dlsym(lib, "xcb_intern_atom_reply");
  if (!intern || !reply) return 0;
  nvn_xcb_atom_reply* r = reply(c, intern(c, 0, (uint16_t)strlen(name), name), NULL);
  if (!r) return 0;
  uint32_t a = r->atom;
  free(r);
  return a;
}

static void set_dark_variant(cef_window_t* window) {
  if (!config.x11) return;
  unsigned long xid = window->get_window_handle(window);
  if (!xid) return;
  void* lib = dlopen("libxcb.so.1", RTLD_NOW | RTLD_LOCAL);
  if (!lib) return;
  void* (*connect)(const char*, int*) = dlsym(lib, "xcb_connect");
  int (*has_error)(void*) = dlsym(lib, "xcb_connection_has_error");
  nvn_xcb_cookie (*change)(void*, uint8_t, uint32_t, uint32_t, uint32_t,
                           uint8_t, uint32_t, const void*) =
      dlsym(lib, "xcb_change_property");
  int (*flush)(void*) = dlsym(lib, "xcb_flush");
  void (*disconnect)(void*) = dlsym(lib, "xcb_disconnect");
  if (connect && has_error && change && flush && disconnect) {
    void* c = connect(NULL, NULL);
    if (c && !has_error(c)) {
      uint32_t variant = xcb_atom(c, lib, "_GTK_THEME_VARIANT");
      uint32_t utf8 = xcb_atom(c, lib, "UTF8_STRING");
      if (variant && utf8) {
        // XCB_PROP_MODE_REPLACE = 0, format 8.
        change(c, 0, (uint32_t)xid, variant, utf8, 8, 4, "dark");
        flush(c);
      }
    }
    if (c) disconnect(c);
  }
  dlclose(lib);
}

static cef_image_t* png_image(const void* png, int len) {
  if (!png || len <= 0) return NULL;
  cef_image_t* img = cef_image_create();
  if (img && !img->add_png(img, 1.0f, png, (size_t)len)) {
    release(img);
    return NULL;
  }
  return img;
}

static void set_icons(cef_window_t* window) {
  // Without these, the window manager shows Chromium's logo.
  cef_image_t* small = png_image(config.icon_small, config.icon_small_len);
  if (small) window->set_window_icon(window, small);  // reference handed over
  cef_image_t* large = png_image(config.icon_large, config.icon_large_len);
  if (large) window->set_window_app_icon(window, large);
}

static void CEF_CALLBACK on_window_created(cef_window_delegate_t* self,
                                           cef_window_t* window) {
  window_delegate* wd = (window_delegate*)self;
  add_ref(wd->view);  // handed over to the window, which keeps the view
  window->base.add_child_view(&window->base, &wd->view->base);
  // Dark until the page paints, instead of a white flash.
  window->base.base.set_background_color(&window->base.base, NVN_BACKGROUND);
  set_icons(window);
  set_dark_variant(window);  // before show: some window managers read it once
  int ww = 0, wh = 0;
  cef_display_t* d = window->get_display(window);
  if (d) {
    cef_rect_t area = d->get_work_area(d);
    ww = area.width;
    wh = area.height;
    release(d);
  }
  cef_size_t size = {0};
  goWindowSize(ww, wh, &size.width, &size.height);
  window->center_window(window, &size);
  window->show(window);
  wd->view->base.request_focus(&wd->view->base);
  release(window);
}

static void CEF_CALLBACK on_window_destroyed(cef_window_delegate_t* self,
                                             cef_window_t* window) {
  release(window);
  window_delegate* wd = (window_delegate*)self;
  release(wd->view);
  wd->view = NULL;
}

static int CEF_CALLBACK can_close(cef_window_delegate_t* self,
                                  cef_window_t* window) {
  release(window);
  window_delegate* wd = (window_delegate*)self;
  if (!wd->view) return 1;
  cef_browser_t* b = wd->view->get_browser(wd->view);
  if (!b) return 1;
  cef_browser_host_t* host = b->get_host(b);
  // Asks the page first (beforeunload, REQ-CLI-020).
  int ok = host->try_close_browser(host);
  release(host);
  release(b);
  return ok;
}

static cef_size_t CEF_CALLBACK get_minimum_size(cef_view_delegate_t* self,
                                                cef_view_t* view) {
  (void)self;
  release(view);
  cef_size_t s = {1024, 640};
  return s;
}

// The window can be resized, maximised and minimised. CEF's C API answers
// false for a callback left NULL, whatever the C++ default: all three must
// be set (a NULL can_resize gave a window of fixed size).
static int CEF_CALLBACK window_yes(cef_window_delegate_t* self,
                                   cef_window_t* window) {
  (void)self;
  release(window);
  return 1;
}

// WM_CLASS and the Wayland app id: "nvn", not Chromium's, so that task
// bars group and name the windows as nvn's.
static int CEF_CALLBACK linux_window_properties(
    cef_window_delegate_t* self, cef_window_t* window,
    cef_linux_window_properties_t* p) {
  (void)self;
  release(window);
  set_str(&p->wm_class_class, "nvn");
  set_str(&p->wm_class_name, "nvn");
  set_str(&p->wayland_app_id, "nvn");
  return 1;
}

static cef_runtime_style_t CEF_CALLBACK window_runtime_style(
    cef_window_delegate_t* self) {
  (void)self;
  return CEF_RUNTIME_STYLE_ALLOY;
}

static void create_window(const char* url) {
  cef_string_t u = {0};
  set_str(&u, url);
  cef_browser_settings_t bs = {0};
  bs.size = sizeof(bs);
  bs.background_color = NVN_BACKGROUND;
  cef_browser_view_t* view = cef_browser_view_create(
      &client, &u, &bs, NULL, NULL, &browser_view_delegate);
  cef_string_clear(&u);
  if (!view) {
    goLoadError("cannot create the browser view", "", ready_sent);
    return;
  }
  window_delegate* wd = calloc(1, sizeof(window_delegate));
  NVN_INIT_BASE(wd->d.base.base.base, obj, sizeof(cef_window_delegate_t));
  wd->d.base.base.get_minimum_size = get_minimum_size;
  wd->d.on_window_created = on_window_created;
  wd->d.on_window_destroyed = on_window_destroyed;
  wd->d.can_close = can_close;
  wd->d.get_window_runtime_style = window_runtime_style;
  wd->d.can_resize = window_yes;
  wd->d.can_maximize = window_yes;
  wd->d.can_minimize = window_yes;
  wd->d.get_linux_window_properties = linux_window_properties;
  wd->view = view;
  pending_windows++;
  release(cef_window_create_top_level(&wd->d));
}

// --- app ----------------------------------------------------------------------

static cef_app_t app;
static cef_browser_process_handler_t browser_process;

static void CEF_CALLBACK on_before_command_line_processing(
    cef_app_t* self, const cef_string_t* process_type,
    cef_command_line_t* command_line) {
  (void)self;
  if (process_type && process_type->length > 0) {
    release(command_line);
    return;
  }
  for (const char** s = config.switches; s && *s; s++) {
    const char* sw = *s + 2;  // "--name=value" or "--name"
    const char* eq = strchr(sw, '=');
    cef_string_t name = {0}, value = {0};
    if (eq) {
      char* n = strndup(sw, (size_t)(eq - sw));
      set_str(&name, n);
      set_str(&value, eq + 1);
      command_line->append_switch_with_value(command_line, &name, &value);
      free(n);
    } else {
      set_str(&name, sw);
      command_line->append_switch(command_line, &name);
    }
    cef_string_clear(&name);
    cef_string_clear(&value);
  }
  release(command_line);
}

static void CEF_CALLBACK on_context_initialized(
    cef_browser_process_handler_t* self) {
  (void)self;
  create_window(config.url);
}

static cef_browser_process_handler_t* CEF_CALLBACK get_browser_process_handler(
    cef_app_t* self) {
  (void)self;
  return &browser_process;
}

// --- entry points ---------------------------------------------------------------

// --- crash report ----------------------------------------------------------------
// A fault in CEF or in this file is reported by Go's handler with Go's
// stacks only. This handler first writes the faulting address and the
// return addresses of the native frames (the build keeps an unstripped
// copy of the helper to map them), then gives the signal back to Go.

// It runs once: a recovered Go nil-pointer panic also goes through it,
// prints a spurious crash line and leaves Go's handler in place for good,
// which is acceptable since the helper's Go code does not rely on recover.
static struct sigaction previous_segv, previous_bus;

static void crash_report(int sig, siginfo_t* info, void* ctx) {
  ucontext_t* uc = (ucontext_t*)ctx;
  uintptr_t pc = 0, sp = 0, fp = 0, ret = 0;
#if defined(__x86_64__)
  pc = (uintptr_t)uc->uc_mcontext.gregs[REG_RIP];
  sp = (uintptr_t)uc->uc_mcontext.gregs[REG_RSP];
  fp = (uintptr_t)uc->uc_mcontext.gregs[REG_RBP];
  ret = *(uintptr_t*)sp;  // after a call to a bad address
#elif defined(__aarch64__)
  pc = (uintptr_t)uc->uc_mcontext.pc;
  sp = (uintptr_t)uc->uc_mcontext.sp;
  fp = (uintptr_t)uc->uc_mcontext.regs[29];
  ret = (uintptr_t)uc->uc_mcontext.regs[30];
#endif
  char buf[512];
  int n = snprintf(buf, sizeof(buf),
                   "nvn-window: crash: signal %d addr 0x%lx pc 0x%lx ret 0x%lx",
                   sig, (unsigned long)info->si_addr, (unsigned long)pc,
                   (unsigned long)ret);
  // Frame pointer chain, as far as it looks sane.
  for (int i = 0; i < 12 && fp > sp && fp - sp < (1 << 20) && n < 480; i++) {
    uintptr_t next = ((uintptr_t*)fp)[0];
    uintptr_t r = ((uintptr_t*)fp)[1];
    n += snprintf(buf + n, sizeof(buf) - (size_t)n, " 0x%lx", (unsigned long)r);
    if (next <= fp) break;
    fp = next;
  }
  buf[n < (int)sizeof(buf) - 1 ? n : (int)sizeof(buf) - 2] = '\n';
  if (write(2, buf, (size_t)(n < (int)sizeof(buf) - 1 ? n + 1 : (int)sizeof(buf) - 1)) < 0) {
  }
  // Back to Go's handler: the faulting instruction runs again.
  sigaction(SIGSEGV, &previous_segv, NULL);
  sigaction(SIGBUS, &previous_bus, NULL);
}

static void install_crash_report(void) {
  struct sigaction sa;
  memset(&sa, 0, sizeof(sa));
  sa.sa_sigaction = crash_report;
  sa.sa_flags = SA_SIGINFO | SA_ONSTACK;
  sigemptyset(&sa.sa_mask);
  sigaction(SIGSEGV, &sa, &previous_segv);
  sigaction(SIGBUS, &sa, &previous_bus);
}

int nvn_init(const nvn_config* cfg, int argc, char** argv) {
  config = *cfg;
  install_crash_report();
  // The C API needs the API version first (include/cef_api_hash.h).
  cef_api_hash(CEF_API_VERSION, 0);
  init_handlers();

  NVN_INIT_BASE(browser_view_delegate.base.base, obj,
                sizeof(browser_view_delegate));
  browser_view_delegate.get_browser_runtime_style = browser_runtime_style;

  NVN_INIT_BASE(browser_process.base, obj, sizeof(browser_process));
  browser_process.on_context_initialized = on_context_initialized;

  NVN_INIT_BASE(app.base, obj, sizeof(app));
  app.on_before_command_line_processing = on_before_command_line_processing;
  app.get_browser_process_handler = get_browser_process_handler;

  cef_main_args_t args = {argc, argv};
  cef_settings_t s = {0};
  s.size = sizeof(s);
  s.no_sandbox = cfg->no_sandbox;
  // Switches come from on_before_command_line_processing only (REQ-CLI-022).
  s.command_line_args_disabled = 1;
  // Go installs its own signal handlers.
  s.disable_signal_handlers = 1;
  s.persist_session_cookies = 0;
  s.log_severity = LOGSEVERITY_WARNING;
  s.remote_debugging_port = cfg->remote_debugging_port;
  s.background_color = NVN_BACKGROUND;

  char path[4096];
  snprintf(path, sizeof(path), "%s/nvn-window-subprocess", cfg->runtime_dir);
  set_str(&s.browser_subprocess_path, path);
  set_str(&s.resources_dir_path, cfg->runtime_dir);
  snprintf(path, sizeof(path), "%s/locales", cfg->runtime_dir);
  set_str(&s.locales_dir_path, path);
  set_str(&s.locale, "en-US");
  // In-memory profile: no cache_path; the root cache directory, which
  // CEF requires, is in the private temporary directory (REQ-CLI-017).
  snprintf(path, sizeof(path), "%s/cef", cfg->tmp_dir);
  set_str(&s.root_cache_path, path);
  snprintf(path, sizeof(path), "%s/cef.log", cfg->tmp_dir);
  set_str(&s.log_file, path);

  int ok = cef_initialize(&args, &s, &app, NULL);
  cef_string_clear(&s.browser_subprocess_path);
  cef_string_clear(&s.resources_dir_path);
  cef_string_clear(&s.locales_dir_path);
  cef_string_clear(&s.locale);
  cef_string_clear(&s.root_cache_path);
  cef_string_clear(&s.log_file);
  return ok;
}

void nvn_run(void) {
  cef_run_message_loop();
  pthread_mutex_lock(&shut_mu);
  shut = 1;
  pthread_mutex_unlock(&shut_mu);
  cef_shutdown();
}

// --- closing from another thread ------------------------------------------------

typedef struct {
  cef_task_t t;
  int force;
} close_task;

static void CEF_CALLBACK close_all_execute(cef_task_t* self) {
  close_task* ct = (close_task*)self;
  pthread_mutex_lock(&shut_mu);
  int late = shut;  // posted just before cef_shutdown started
  pthread_mutex_unlock(&shut_mu);
  if (late) return;
  if (ct->force) {
    closing = 1;
    force_closing = 1;  // windows still being created close on arrival
  }
  if (browser_count == 0) {
    quit_if_all_closed();
    return;
  }
  // Copy with references: closing may change the list and free browsers.
  cef_browser_t* list[MAX_BROWSERS];
  int n = browser_count;
  memcpy(list, browsers, sizeof(list[0]) * (size_t)n);
  for (int i = 0; i < n; i++) add_ref(list[i]);
  for (int i = 0; i < n; i++) {
    if (ct->force) {
      cef_browser_host_t* host = list[i]->get_host(list[i]);
      host->close_browser(host, 1);
      release(host);
    } else {
      close_window_of(list[i]);
    }
  }
  for (int i = 0; i < n; i++) release(list[i]);
}

void nvn_close_all(int force) {
  pthread_mutex_lock(&shut_mu);
  if (!shut) {
    close_task* ct = calloc(1, sizeof(close_task));
    NVN_INIT_BASE(ct->t.base, obj, sizeof(cef_task_t));
    ct->t.execute = close_all_execute;
    ct->force = force;
    cef_post_task(TID_UI, &ct->t);
  }
  pthread_mutex_unlock(&shut_mu);
}

// --- sandbox probe -----------------------------------------------------------------

int nvn_userns_works(void) {
  // The child only calls async-signal-safe functions: safe in a
  // multi-threaded process.
  pid_t pid = fork();
  if (pid < 0) return 0;
  // Chromium's sandbox creates a user namespace, then PID and network
  // namespaces inside it: a seccomp profile can allow one and not the other.
  if (pid == 0) {
    if (unshare(CLONE_NEWUSER) != 0) _exit(1);
    _exit(unshare(CLONE_NEWPID | CLONE_NEWNET) == 0 ? 0 : 1);
  }
  int status = 0;
  if (waitpid(pid, &status, 0) != pid) return 0;
  return WIFEXITED(status) && WEXITSTATUS(status) == 0;
}
