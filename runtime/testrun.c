// The side of "alloyc test" that is in the test program (driver/testworker.go
// has the other). The program is a worker: it reads from descriptor 3 which test
// to run next and how, and writes to descriptor 4 what became of it.
//
//	c 12    run test 12 in a copy of this process
//	g 12    run test 12 in this process, and go on after it
//	S 12 P  test 12 runs in process P, which leads a process group
//	R 12 F  it returned; F is 1 if it reported a failure
//	E 12 W  it has ended; W is what waitpid gave. L in place of E: programs
//	        that it started were still running
//
// The copy is made with fork before the runtime has started a thread, so it is
// as good as a new process and is there at once. A test that takes the process
// with it leaves the E out, and alloyc sees the end of the worker instead.
#include "rt_internal.h"
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>
#ifdef __linux__
#include <sys/prctl.h>
#endif

enum { ORDERS = 3, REPORTS = 4 };

static const char *dir;  // of the run: N.out is what test N prints, N its files
static int current;
static bool running, copy;

static void report(char what, long a, long b) {
  char s[64];
  int n = snprintf(s, sizeof s, "%c %ld %ld\n", what, a, b);
  if (write(REPORTS, s, (size_t)n) != n) _exit(3);  // alloyc has gone
}

// order reads the next line; false at the end.
static bool order(char *how, int *test) {
  char s[32];
  size_t n = 0;
  for (;;) {
    ssize_t r = read(ORDERS, s + n, 1);
    if (r < 0 && errno == EINTR) continue;
    if (r <= 0 || n + 1 == sizeof s) return false;
    if (s[n++] == '\n') break;
  }
  s[n] = 0;
  return sscanf(s, "%c %d", how, test) == 2;
}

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
  rt_print_trace();  // if it is computing
  rt_print_waiting();
}

static void begin(int test) {
  char s[4096];
  snprintf(s, sizeof s, "%s/%d.out", dir, test);
  int fd = open(s, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
  if (fd < 0 || dup2(fd, 1) < 0 || dup2(fd, 2) < 0) _exit(3);
  close(fd);
  // What the test leaves in its temporary directory is removed with it.
  snprintf(s, sizeof s, "%s/%d", dir, test);
  if (mkdir(s, 0700) != 0 || setenv("TMPDIR", s, 1) != 0) _exit(3);
  current = test;
  running = true;
}

// Waits for the copy that runs a test, and for nothing it left behind.
static void see_off(int test, pid_t p) {
  int status, rest;
  while (waitpid(p, &status, 0) < 0 && errno == EINTR) {}
  // What the test started belongs to its process group, and to us now.
  pid_t left;
  while ((left = waitpid(-p, &rest, WNOHANG)) > 0) {}
  if (left == 0) {
    kill(-p, SIGKILL);
    while (waitpid(-p, &rest, 0) > 0 || errno == EINTR) {}
  }
  report(left == 0 ? 'L' : 'E', test, status);
}

// rt_test_next returns the number of the test to run, or -1 at the end. In a
// copy it returns once.
int64_t rt_test_next(void) {
  if (!dir) {
    int64_t n;
    dir = (const char *)rt_argv(1, &n);
    fcntl(ORDERS, F_SETFD, FD_CLOEXEC);
    fcntl(REPORTS, F_SETFD, FD_CLOEXEC);
#ifdef __linux__
    prctl(PR_SET_CHILD_SUBREAPER, 1);
#endif
    atexit(at_exit);
    struct sigaction sa = {.sa_handler = on_quit, .sa_flags = SA_ONSTACK};
    sigaction(SIGQUIT, &sa, NULL);
  }
  char how;
  int test;
  while (order(&how, &test)) {
    if (how == 'g') {
      report('S', test, getpid());
      begin(test);
      return test;
    }
    pid_t p = rt_mt && !rt_seeded_on ? -1 : fork();  // a seeded run has no threads
    if (p < 0) _exit(3);
    if (p == 0) {
      setpgid(0, 0);
      close(ORDERS);
      copy = true;
      begin(test);
      return test;
    }
    setpgid(p, p);  // whoever comes first
    report('S', test, p);
    see_off(test, p);
  }
  return -1;
}

// rt_test_end is called when a test has returned.
void rt_test_end(bool failed) {
  rt_out_flush();
  running = false;
  report('R', current, failed);
  if (copy) _exit(0);
  report('E', current, 0);
}

// rt_test_fatal ends the test here.
_Noreturn void rt_test_fatal(void) {
  rt_out_flush();
  running = false;
  report('R', current, 1);
  _exit(1);
}
