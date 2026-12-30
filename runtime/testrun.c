// The side of "alloyc test" that is in the test program (driver/testworker.go
// has the other). The program is a worker: it reads from descriptor 3 which test
// to run next and how, and writes to descriptor 4 what became of it.
//
//	c 12 7 5 T  run test 12 in a copy of this process, as turn 7, with the task
//	            order of seed 5, or of ALLOY_SCHED_SEED if it is 0. T is "-", or
//	            for one attempt of its property check "+" and the tape, or "*"
//	            and where to start random draws
//	g 12 7 5 T  the same in this process, and go on after it
//	p 12 7 5 T  the same, but it is the only one, and what it leaves running is stopped
//	B 7 0   it has begun a property check
//	D 7 V   the check has drawn V
//	F 7 N   something in the check has failed it, for the first time: the N
//	        bytes that follow are where, a zero byte, and what was said
//	V 7 N   the check is over: it passed if N is -1, else it failed, and the N
//	        bytes that follow are what it said
//	S 7 P   turn 7 runs in process P, which leads a process group
//	R 7 O   the test is over: O is 0 if it returned and all is well, 1 if it has
//	        failed, 2 if it was skipped; 4 more if tasks could have run in another
//	        order
//	W 7 N   it waits for the names in the N bytes that follow, each with a zero
//	        byte after it, or until no other test runs if N is 0. A line on
//	        descriptor 3 that begins with "!" says that it may go on
//	E 7 W   it has ended; W is what waitpid gave. L in place of E: programs that
//	        it started were still running, and have been stopped
//
// The turns are there because a daemon that a test in C made may still report
// when the next test runs. The copy is made with fork before the runtime has
// started a thread, so it is as good as a new process and is there at once. A
// test that takes the process with it leaves the E out, and alloyc sees the end
// of the worker instead.
#include "rt_internal.h"
#include <dirent.h>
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
#ifdef __APPLE__
#include <libproc.h>
#endif

enum { MAX_NAMES = 4000, NOTED = 256 };
static int orders = 3, reports = 4;

static const char *dir;  // of the run: N.out is what test N prints, N its files
static int test;         // that runs
static int current;      // its turn, which all reports name
static char mode;        // how the test runs now: c, g or p
static _Atomic bool running;
static _Atomic uint64_t noted[NOTED];
static _Atomic bool failed;  // in any part
static _Atomic bool waited;  // it has called rt_test_wait
static char *tape;            // for t.Check, or NULL
static rt_spin reporting;     // tasks report one at a time
static _Atomic bool checked;  // it has called t.Check
static _Atomic bool checking; // and the check has not returned
static _Atomic bool told;     // where the check first failed

// fail ends a process that can't go on. The test it was to run has failed.
static _Noreturn void fail(const char *what) {
  const char *why = strerror(errno);
  rt_write(2, (const uint8_t *)what, (int64_t)strlen(what));
  rt_write(2, (const uint8_t *)": ", 2);
  rt_write(2, (const uint8_t *)why, (int64_t)strlen(why));
  rt_write(2, (const uint8_t *)"\n", 1);
  _exit(3);
}

// A test in C may have written to the pipe: a line of our own begins anew.
static void report(char what, long x) {
  char s[64];
  int n = snprintf(s, sizeof s, "\n%c %d %ld\n", what, current, x);
  if (write(reports, s, (size_t)n) != n) fail("the test program can't reach alloyc");
}

static void send_all(const void *b, size_t n) {
  for (const char *p = b; n;) {
    ssize_t w = write(reports, p, n);
    if (w < 0 && errno == EINTR) continue;
    if (w <= 0) fail("the test program can't reach alloyc");
    p += w;
    n -= (size_t)w;
  }
}

// say sends a report of the test that runs, of one or two parts, with nothing of
// another task in between.
static void say(const void *a, size_t n, const void *b, size_t m) {
  rt_spin_lock(&reporting);
  send_all(a, n);
  if (m) send_all(b, m);
  rt_spin_unlock(&reporting);
}

static void report_over(int64_t outcome) {
  rt_spin_lock(&reporting);
  report('R', outcome + (rt_sched_chose() ? 4 : 0));
  rt_spin_unlock(&reporting);
}

typedef struct {
  char how;
  int test, turn;
  unsigned seed;
  const char *tape;  // until the next order
} order;

// next_order reads a line; false at the end.
static bool next_order(order *o) {
  static char *in;
  static size_t len, cap, at;  // what is before at is done with
  for (;;) {
    char *s = in + at, *end = at < len ? memchr(s, '\n', len - at) : NULL;
    if (end) {
      *end = 0;
      at += (size_t)(end - s) + 1;
      int n = 0;
      bool ok = sscanf(s, "%c %d %d %u %n", &o->how, &o->test, &o->turn, &o->seed, &n) == 4 && n;
      o->tape = s + n;
      return ok;
    }
    if (at) memmove(in, s, len - at);
    len -= at;
    at = 0;
    if (cap - len < 4096 && !(in = realloc(in, cap = 2 * cap + 8192))) fail("reading an order");
    ssize_t r = read(orders, in + len, cap - len);
    if (r < 0 && errno == EINTR) continue;
    if (r <= 0) return false;
    len += (size_t)r;
  }
}

// What C has printed is still in its buffer.
static void flush(void) {
  rt_out_flush();
  fflush(stdout);
}

// A test passes by returning. One that ends the program, with os.Exit(0) or from
// C, hasn't.
static void at_exit(void) {
  if (!running) return;
  fflush(stdout);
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
static void note_use(char how, const char *what) {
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
  snprintf(at, sizeof at, "%s/%d.use", dir, test);
  int fd = open(at, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
  if (fd < 0) return;  // the test may have used up all descriptors
  if (write(fd, s, n) != (ssize_t)n) fail(at);
  close(fd);
}

static void note(char how, const char *what) {
  int e = errno;
  note_use(how, what);
  errno = e;
}

static void begin(const order *o) {
  char s[4096];
  mode = o->how;
  current = o->turn;
  if (rt_seeded_on) rt_sched_seed(o->seed ? o->seed : strtoull(getenv("ALLOY_SCHED_SEED"), NULL, 10));
  free(tape);
  tape = *o->tape == '-' ? NULL : strdup(o->tape);
  report('S', getpid());  // before what it reports itself
  snprintf(s, sizeof s, "%s/%d.out", dir, o->test);
  int fd = open(s, O_WRONLY | O_CREAT | O_APPEND | O_CLOEXEC, 0600);
  if (fd < 0 || dup2(fd, 1) < 0 || dup2(fd, 2) < 0) fail(s);
  close(fd);
  if (fcntl(0, F_GETFD) < 0) (void)!open("/dev/null", O_RDONLY);  // the last test has closed it
  // What the test leaves in its temporary directory is removed with it.
  snprintf(s, sizeof s, "%s/%d", dir, o->test);
  if (mkdir(s, 0700) != 0 || setenv("TMPDIR", s, 1) != 0) fail(s);
  failed = waited = checked = checking = told = false;
  test = o->test;
  for (int i = 0; i < NOTED; i++) atomic_store_explicit(&noted[i], 0, memory_order_relaxed);
  rt_note = note;
  running = true;
}

// kill_children kills the processes that are children of this one.
static void kill_children(void) {
#ifdef __APPLE__
  pid_t pids[256] = {0};
  proc_listchildpids(getpid(), pids, sizeof pids - sizeof *pids);
  for (int i = 0; pids[i] > 0; i++) kill(pids[i], SIGKILL);
#else
  DIR *d = opendir("/proc/self/task");
  if (!d) return;
  for (struct dirent *e; (e = readdir(d));) {
    char s[300];
    snprintf(s, sizeof s, "/proc/self/task/%s/children", e->d_name);
    FILE *f = e->d_name[0] == '.' ? NULL : fopen(s, "re");
    for (int p; f && fscanf(f, "%d", &p) == 1;) kill(p, SIGKILL);
    if (f) fclose(f);
  }
  closedir(d);
#endif
}

static void nap(int ms) { nanosleep(&(struct timespec){.tv_nsec = ms * 1000000l}, NULL); }

// see_off stops the programs that a test has left running, and says whether there
// were any. group is that of a copy, which has ended, or 0 for this process.
static bool see_off(pid_t group) {
  bool any = false;
  for (int i = 0; i < 200; i++) {
    int status;
    pid_t p;
    while ((p = waitpid(-1, &status, WNOHANG)) > 0 || (p < 0 && errno == EINTR)) {}
    if (p < 0) break;  // no more children
    any = true;
    if (group) kill(-group, SIGKILL);
    kill_children();
    nap(1);
  }
#ifndef __linux__
  // On Linux the children of one that has ended are ours now, also if they left the
  // group. Elsewhere only the group tells of them, and those that are just ending
  // still count.
  for (int i = 0; group && kill(-group, 0) == 0; i++) {
    if (i == 10) {
      kill(-group, SIGKILL);
      return true;
    }
    nap(10);
  }
#endif
  return any;
}

static void start(void) {
  int64_t n;
  dir = (const char *)rt_argv(1, &n);
  // Out of the way of tests that try descriptors by their number.
  int o = fcntl(orders, F_DUPFD_CLOEXEC, 200), r = fcntl(reports, F_DUPFD_CLOEXEC, 200);
  if (o >= 0 && r >= 0) {
    close(orders);
    close(reports);
    orders = o;
    reports = r;
  } else {
    fcntl(orders, F_SETFD, FD_CLOEXEC);
    fcntl(reports, F_SETFD, FD_CLOEXEC);
  }
#ifdef __linux__
  prctl(PR_SET_CHILD_SUBREAPER, 1);
#endif
  // Tests print to a file, where C would keep all until the end, also if it is
  // stopped before that.
  setvbuf(stdout, NULL, _IOLBF, 0);
  atexit(at_exit);
  struct sigaction sa = {.sa_handler = on_quit, .sa_flags = SA_ONSTACK};
  sigaction(SIGQUIT, &sa, NULL);
}

// rt_test_next returns the number of the test to run, or -1 at the end. In a
// copy it returns once.
int64_t rt_test_next(void) {
  if (!dir) start();
  order o;
  while (next_order(&o)) {
    if (o.how == '!') continue;  // for a test that ended while it waited
    if (o.how != 'c') {
      begin(&o);
      return o.test;
    }
    current = o.turn;
    if (rt_mt && !rt_seeded_on) _exit(3);  // it can't be: a seeded run has no threads
    pid_t p = fork();
    if (p < 0) fail("fork");
    if (p == 0) {
      setpgid(0, 0);
      begin(&o);
      return o.test;
    }
    setpgid(p, p);  // whoever comes first
    int status;
    while (waitpid(p, &status, 0) < 0 && errno == EINTR) {}
    report(see_off(p) ? 'L' : 'E', status);
  }
  return -1;
}

// rt_test_end is called when a test has returned.
void rt_test_end(bool has_failed) {
  flush();
  running = false;
  report_over(has_failed || failed);
  if (mode == 'c') _exit(0);
  report(mode == 'p' && see_off(0) ? 'L' : 'E', 0);
}

// rt_check_fail tells alloyc where the check failed and with what message, so
// that it shrinks toward the same failure. All of the message: cut off, it could
// differ from that of a smaller input in more than its values.
void rt_check_fail(const uint8_t *msg, int64_t n) {
  if (!running || !checking || atomic_exchange(&told, true)) return;
  char place[1024], head[64 + sizeof place];
  size_t at = rt_trace_place(place, sizeof place);
  size_t k = (size_t)snprintf(head, 64, "\nF %d %zu\n", current, at + 1 + (size_t)n);
  memcpy(head + k, place, at);
  k += at;
  head[k++] = 0;
  say(head, k, msg, (size_t)n);
}

// rt_test_fail notes that the test has failed, whatever becomes of the part that
// says so.
void rt_test_fail(void) {
  rt_check_fail(NULL, 0);
  failed = true;
}

// rt_test_leave ends the test here, with an outcome as in R.
_Noreturn void rt_test_leave(int64_t outcome) {
  if (outcome == 1) rt_check_fail(NULL, 0);
  flush();
  if (!atomic_exchange(&running, false)) {
    for (;;) pause();  // another task was first, and ends the process
  }
  report_over(failed ? 1 : outcome);
  _exit(1);
}

// rt_test_wait waits as W says. It returns false if the test has waited before.
bool rt_test_wait(const uint8_t *names, int64_t n) {
  if (!running) return true;
  if (atomic_exchange(&waited, true)) return false;
  // One write, or a report of another task could come in between.
  char s[MAX_NAMES + 64];
  int k = snprintf(s, 64, "\nW %d %ld\n", current, (long)n);
  if (n > MAX_NAMES) rt_panic_msg("t.Lock: the names are too long");
  memcpy(s + k, names, (size_t)n);
  k += (int)n;
  say(s, (size_t)k, NULL, 0);
  order o;
  rt_before_block();
  while (next_order(&o) && o.how != '!') {}
  rt_after_block();
  note('L', "");
  return true;
}

// rt_test_tape returns the tape that t.Check is to use, or a length of -1.
const uint8_t *rt_test_tape(int64_t *n) {
  if (atomic_exchange(&checked, true)) rt_panic_msg("testing: alloyc test supports one Check per test");
  rt_spin_lock(&reporting);
  report('B', 0);
  rt_spin_unlock(&reporting);
  checking = true;
  *n = tape ? (int64_t)strlen(tape) : -1;
  return (const uint8_t *)tape;
}

// What t.Check does goes to alloyc as it happens, so that it has the draws also
// of a run that ends in the middle, and so that nothing a test prints counts.
void rt_check_draw(uint64_t v) {
  if (!running) return;
  char s[64];
  say(s, (size_t)snprintf(s, sizeof s, "\nD %d %llu\n", current, (unsigned long long)v), NULL, 0);
}

// rt_check_done says that the check has returned. n is the length of the message
// it failed with, or -1 if it passed.
void rt_check_done(const uint8_t *msg, int64_t n) {
  if (!running) return;
  checking = false;
  char s[64];
  int k = snprintf(s, sizeof s, "\nV %d %ld\n", current, (long)n);
  say(s, (size_t)k, msg, n > 0 ? (size_t)n : 0);
}
