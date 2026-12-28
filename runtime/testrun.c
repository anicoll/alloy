// The side of "alloyc test" that is in the test program (driver/testworker.go
// has the other). The program is a worker: it reads from descriptor 3 which test
// to run next and how, and writes to descriptor 4 what became of it.
//
//	c 12 5  run test 12 in a copy of this process, with the task order of seed 5,
//	        or of ALLOY_SCHED_SEED if it is 0
//	g 12 5  the same in this process, and go on after it
//	S 12 P  test 12 runs in process P, which leads a process group
//	R 12 O  it is over: O is 0 if it returned and all is well, 1 if it has failed,
//	        2 if it was skipped; 4 more if tasks could have run in another order
//	W 12 N  it waits for the names in the N bytes that follow, each with a zero
//	        byte after it, or until no other test runs if N is 0. A line on
//	        descriptor 3 that begins with "!" says that it may go on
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

enum { ORDERS = 3, REPORTS = 4, MAX_NAMES = 4000, NOTED = 256 };

static const char *dir;  // of the run: N.out is what test N prints, N its files
static int current;
static bool copy;
static _Atomic bool running;
static _Atomic uint64_t noted[NOTED];
static _Atomic bool waited;  // the test has called rt_test_wait

static void report(char what, long a, long b) {
  char s[64];
  int n = snprintf(s, sizeof s, "%c %ld %ld\n", what, a, b);
  if (write(REPORTS, s, (size_t)n) != n) _exit(3);  // alloyc has gone
}

// order reads the next line; false at the end.
static bool order(char *how, int *test, unsigned *seed) {
  char s[32];
  size_t n = 0;
  for (;;) {
    ssize_t r = read(ORDERS, s + n, 1);
    if (r < 0 && errno == EINTR) continue;
    if (r <= 0 || n + 1 == sizeof s) return false;
    if (s[n++] == '\n') break;
  }
  s[n] = 0;
  return sscanf(s, "%c %d %u", how, test, seed) == 3;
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

// note writes down that the test uses a file or port, for alloyc to compare with
// what other tests use. It goes straight to N.use, a line with a zero byte at its
// end, so that nothing is lost if the test panics. What is there already is left
// out, going by a hash.
static void note(char how, const char *what) {
  if (!atomic_load(&running)) return;
  char s[2 * 4096 + 8], at[4096];
  size_t n = 1;
  s[0] = how;
  if (how != 'P' && how != 'L' && what[0] != '/') {
    if (!getcwd(at, sizeof at)) return;
    n += (size_t)snprintf(s + n, sizeof at, "%s/", at);
  }
  size_t len = strlen(what);
  if (len >= 4096) return;
  memcpy(s + n, what, len + 1);
  n += len + 1;
  uint64_t h = 14695981039346656037u;
  for (size_t i = 0; i < n; i++) h = (h ^ (uint8_t)s[i]) * 1099511628211u;
  if (atomic_exchange_explicit(&noted[h % NOTED], h, memory_order_relaxed) == h) return;
  snprintf(at, sizeof at, "%s/%d.use", dir, current);
  int fd = open(at, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
  if (fd < 0) return;  // the test may have used up all descriptors
  if (write(fd, s, n) != (ssize_t)n) _exit(3);
  close(fd);
}

static void begin(int test, unsigned seed) {
  char s[4096];
  snprintf(s, sizeof s, "%s/%d.out", dir, test);
  int fd = open(s, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
  if (fd < 0 || dup2(fd, 1) < 0 || dup2(fd, 2) < 0) _exit(3);
  close(fd);
  // What the test leaves in its temporary directory is removed with it.
  snprintf(s, sizeof s, "%s/%d", dir, test);
  if (mkdir(s, 0700) != 0 || setenv("TMPDIR", s, 1) != 0) _exit(3);
  current = test;
  if (rt_seeded_on) rt_sched_seed(seed ? seed : strtoull(getenv("ALLOY_SCHED_SEED"), NULL, 10));
  atomic_store(&waited, false);
  for (int i = 0; i < NOTED; i++) atomic_store_explicit(&noted[i], 0, memory_order_relaxed);
  rt_note = note;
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
  unsigned seed;
  while (order(&how, &test, &seed)) {
    if (how == '!') continue;  // for a test that ended while it waited
    if (how == 'g') {
      report('S', test, getpid());
      begin(test, seed);
      return test;
    }
    pid_t p = rt_mt && !rt_seeded_on ? -1 : fork();  // a seeded run has no threads
    if (p < 0) _exit(3);
    if (p == 0) {
      setpgid(0, 0);
      report('S', test, getpid());  // before what it reports itself
      copy = true;
      begin(test, seed);
      return test;
    }
    setpgid(p, p);  // whoever comes first
    see_off(test, p);
  }
  return -1;
}

// rt_test_end is called when a test has returned.
void rt_test_end(bool failed) {
  rt_out_flush();
  running = false;
  report('R', current, failed + (rt_sched_chose() ? 4 : 0));
  if (copy) _exit(0);
  report('E', current, 0);
}

// rt_test_leave ends the test here, with an outcome as in R.
_Noreturn void rt_test_leave(int64_t outcome) {
  rt_out_flush();
  if (!atomic_exchange(&running, false)) {
    for (;;) pause();  // another task was first, and ends the process
  }
  report('R', current, outcome);
  _exit(1);
}

// rt_test_wait waits as W says. It returns false if the test has waited before.
bool rt_test_wait(const uint8_t *names, int64_t n) {
  if (!running) return true;
  if (atomic_exchange(&waited, true)) return false;
  // One write, or a report of another task could come in between.
  char s[MAX_NAMES + 64];
  int k = snprintf(s, 64, "W %d %ld\n", current, (long)n);
  if (n > MAX_NAMES) rt_panic_msg("t.Lock: the names are too long");
  memcpy(s + k, names, (size_t)n);
  k += (int)n;
  if (write(REPORTS, s, (size_t)k) != k) _exit(3);
  char how;
  int test;
  unsigned seed;
  rt_before_block();
  while (order(&how, &test, &seed) && how != '!') {}
  rt_after_block();
  note('L', "");
  return true;
}
