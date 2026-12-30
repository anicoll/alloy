// What a program built by "alloyc test" needs while it runs a test.
#include "rt_internal.h"
#include <signal.h>
#include <stdlib.h>
#include <unistd.h>

static bool running;

// A test passes by returning. One that ends the program, with os.Exit(0) or from
// C, hasn't.
static void at_exit(void) {
  if (!running) return;
  static const char m[] = "    the test ended the program before it returned\n";
  rt_write(1, (const uint8_t *)m, sizeof m - 1);
  _exit(1);
}

// alloyc sends SIGQUIT when the time is up.
static void on_quit(int sig) {
  (void)sig;
  rt_out_flush_panic(false);
  rt_print_trace();
  _exit(2);
}

void rt_test_begin(void) {
  running = true;
  atexit(at_exit);
  struct sigaction sa = {.sa_handler = on_quit, .sa_flags = SA_ONSTACK};
  sigaction(SIGQUIT, &sa, NULL);
}

void rt_test_end(void) { running = false; }
