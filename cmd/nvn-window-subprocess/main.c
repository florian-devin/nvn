// nvn-window-subprocess: the executable of CEF's sub-processes (renderer,
// GPU, utility, zygote) for the embedded window (REQ-CLI-019). Chromium
// forks the zygote and the sandboxed processes from it without exec, and
// its namespace sandbox needs a single-threaded process, which a Go
// program never is: so this is C, and does nothing but hand over to CEF.
// Built by scripts/runtime/build-helper.sh against the CEF distribution.
#include "include/capi/cef_app_capi.h"
#include "include/cef_api_hash.h"

int main(int argc, char** argv) {
  cef_api_hash(CEF_API_VERSION, 0);
  cef_main_args_t args = {argc, argv};
  return cef_execute_process(&args, NULL, NULL);
}
