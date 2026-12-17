// C side of nvn-window: the CEF C API objects (app, client, handlers,
// Views delegates). Decisions are made in Go (policy.go, switches.go);
// this file only wires CEF's callbacks to them.
#ifndef NVN_WINDOW_GLUE_H
#define NVN_WINDOW_GLUE_H

typedef struct {
  const char* runtime_dir;   // the runtime directory (libexec/nvn)
  const char* tmp_dir;       // the private temporary directory
  const char* url;           // the launch URL (with its token)
  const char* crash_page;    // data: URL shown after a renderer crash
  const char** switches;     // Chromium switches, NULL-terminated
  int no_sandbox;            // 1: no renderer sandbox (REQ-CLI-019)
  int devtools;              // 1: developer tools allowed
  int remote_debugging_port; // window_test builds only, else 0
  int x11;                   // 1: Chromium's X11 backend (not Wayland)
  const void* icon_small;    // PNG of the window icon (title bar)
  int icon_small_len;
  const void* icon_large;    // PNG of the application icon (task bar)
  int icon_large_len;
} nvn_config;

// nvn_init initialises CEF; it returns 0 on failure.
int nvn_init(const nvn_config* cfg, int argc, char** argv);
// nvn_run runs the message loop until the last window closed or
// nvn_close_all, then shuts CEF down.
void nvn_run(void);
// nvn_close_all closes every window from any thread: force = 1 without
// asking the page (stdin closed), 0 like Ctrl+Q.
void nvn_close_all(int force);
// nvn_userns_works reports whether a child process can create a user
// namespace, which Chromium's namespace sandbox needs (REQ-CLI-019).
int nvn_userns_works(void);

#endif
