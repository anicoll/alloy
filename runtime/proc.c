// Child processes (posix_spawn) and signals.
#include "rt_internal.h"
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <pthread.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <sys/wait.h>
#include <unistd.h>

extern char **environ;

// spawn flags: which of the three standard streams get a pipe, or /dev/null.
enum { PIPE_IN = 1, PIPE_OUT = 2, PIPE_ERR = 4, NULL_IN = 8, MERGE_ERR = 16 };

// split turns "a\0b\0" into an argument vector. The strings point into blob.
static char **split(char *blob, int64_t len) {
  int64_t n = 0;
  for (int64_t i = 0; i < len; i++) n += blob[i] == 0;
  char **v = calloc((size_t)n + 1, sizeof *v);
  if (!v) rt_fatal("out of memory");
  int64_t at = 0;
  for (int64_t i = 0; i < n; i++) {
    v[i] = blob + at;
    at += (int64_t)strlen(blob + at) + 1;
  }
  return v;
}

static char *copy(const uint8_t *p, int64_t n) {
  char *s = malloc((size_t)n + 1);
  if (!s) rt_fatal("out of memory");
  if (n) memcpy(s, p, (size_t)n);
  s[n] = 0;
  return s;
}

static void close_if(int fd) {
  if (fd >= 0) close(fd);
}

// rt_spawn starts argv[0], looked up on PATH. argv and env are NUL-terminated
// strings one after another; env_len < 0 inherits the environment. fds gets
// this process's ends of the pipes, or -1. It returns the pid, or -errno.
RT_NOINLINE int64_t rt_spawn(const uint8_t *argv, int64_t argv_len, const uint8_t *env, int64_t env_len,
                             const uint8_t *dir, int64_t dir_len, int64_t flags, int32_t *fds) {
  char *ab = copy(argv, argv_len);
  char **av = split(ab, argv_len);
  char *eb = env_len < 0 ? NULL : copy(env, env_len);
  char **ev = eb ? split(eb, env_len) : environ;
  char *cwd = dir_len ? copy(dir, dir_len) : NULL;
  int in[2] = {-1, -1}, out[2] = {-1, -1}, err[2] = {-1, -1};
  int rc = 0;
  pid_t pid = -1;
  posix_spawn_file_actions_t fa;
  posix_spawnattr_t at;
  posix_spawn_file_actions_init(&fa);
  posix_spawnattr_init(&at);
  rt_out_flush();  // what was printed comes before the child's output
  if (flags & PIPE_IN) atomic_store(&rt_child_pipes, true);
  if (((flags & PIPE_IN) && os_pipe(in)) || ((flags & PIPE_OUT) && os_pipe(out)) ||
      ((flags & PIPE_ERR) && os_pipe(err)))
    rc = errno;
  if (!rc) {
    if (flags & PIPE_IN) posix_spawn_file_actions_adddup2(&fa, in[0], 0);
    else if (flags & NULL_IN) posix_spawn_file_actions_addopen(&fa, 0, "/dev/null", O_RDONLY, 0);
    else os_spawn_inherit(&fa, 0);
    if (flags & PIPE_OUT) posix_spawn_file_actions_adddup2(&fa, out[1], 1);
    else os_spawn_inherit(&fa, 1);
    if (flags & PIPE_ERR) posix_spawn_file_actions_adddup2(&fa, err[1], 2);
    else if (flags & MERGE_ERR) posix_spawn_file_actions_adddup2(&fa, 1, 2);
    else os_spawn_inherit(&fa, 2);
    if (cwd) rc = os_spawn_chdir(&fa, cwd);
  }
  if (!rc) {
    // The child starts with default signal handling and nothing blocked.
    sigset_t all, none;
    sigfillset(&all);
    sigemptyset(&none);
    posix_spawnattr_setsigdefault(&at, &all);
    posix_spawnattr_setsigmask(&at, &none);
    posix_spawnattr_setflags(&at, POSIX_SPAWN_SETSIGDEF | POSIX_SPAWN_SETSIGMASK | OS_SPAWN_FLAGS);
    rt_before_block();
    rc = av[0] ? posix_spawnp(&pid, av[0], &fa, &at, av, ev) : ENOENT;
    rt_after_block();
  }
  posix_spawn_file_actions_destroy(&fa);
  posix_spawnattr_destroy(&at);
  close_if(in[0]);
  close_if(out[1]);
  close_if(err[1]);
  if (rc) {
    close_if(in[1]);
    close_if(out[0]);
    close_if(err[0]);
    in[1] = out[0] = err[0] = -1;
  }
  fds[0] = in[1];
  fds[1] = out[0];
  fds[2] = err[0];
  free(av);
  free(ab);
  if (eb) free(ev);
  free(eb);
  free(cwd);
  return rc ? -(int64_t)rc : (int64_t)pid;
}

// A growing buffer the Alloy side takes over: rt_alloc'ed, *cap bytes.
typedef struct {
  uint8_t *p;
  int64_t len, cap;
} buf;

static bool drain(int fd, buf *b) {
  if (b->cap - b->len < 4096) {
    int64_t cap = b->cap ? b->cap * 2 : 8192;
    b->p = b->cap ? rt_realloc(b->p, b->cap, cap) : rt_alloc(cap);
    b->cap = cap;
  }
  ssize_t r = read(fd, b->p + b->len, (size_t)(b->cap - b->len));
  if (r > 0) b->len += r;
  return r > 0 || (r < 0 && (errno == EINTR || errno == EAGAIN));
}

// rt_communicate feeds input to the child and collects its output until the
// pipes close, then closes them. It returns false if the task was cancelled;
// the child is killed then.
RT_NOINLINE bool rt_communicate(int64_t pid, int32_t *fds, const uint8_t *input, int64_t input_len,
                                uint8_t **out, int64_t *out_len, int64_t *out_cap, uint8_t **errp,
                                int64_t *err_len, int64_t *err_cap) {
  int in = fds[0], o = fds[1], e = fds[2];
  buf ob = {0}, eb = {0};
  int64_t sent = 0;
  bool ok = true;
  // A child that stops reading must give EPIPE, not kill us.
  sigset_t pipes, old;
  sigemptyset(&pipes);
  sigaddset(&pipes, SIGPIPE);
  pthread_sigmask(SIG_BLOCK, &pipes, &old);
  if (in >= 0) {
    if (input_len == 0) {
      close(in);
      in = -1;
    } else {
      fcntl(in, F_SETFL, O_NONBLOCK);
    }
  }
  while (in >= 0 || o >= 0 || e >= 0) {
    if (rt_cancelled()) {
      kill((pid_t)pid, SIGKILL);
      ok = false;
      break;
    }
    struct pollfd p[3] = {{in, POLLOUT, 0}, {o, POLLIN, 0}, {e, POLLIN, 0}};
    rt_before_block();
    int n = poll(p, 3, 50);
    rt_after_block();
    if (n <= 0) continue;
    if (p[0].revents) {
      ssize_t w = write(in, input + sent, (size_t)(input_len - sent));
      if (w > 0) sent += w;
      if (sent == input_len || (w < 0 && errno != EAGAIN && errno != EINTR)) {
        close(in);
        in = -1;
      }
    }
    if (p[1].revents && !drain(o, &ob)) {
      close(o);
      o = -1;
    }
    if (p[2].revents && !drain(e, &eb)) {
      close(e);
      e = -1;
    }
  }
  close_if(in);
  close_if(o);
  close_if(e);
  fds[0] = fds[1] = fds[2] = -1;
  os_take_sigpipe();
  pthread_sigmask(SIG_SETMASK, &old, NULL);
  *out = ob.p;
  *out_len = ob.len;
  *out_cap = ob.cap;
  *errp = eb.p;
  *err_len = eb.len;
  *err_cap = eb.cap;
  return ok;
}

// rt_wait waits for a child. It returns its exit code, 128 + the signal that
// ended it (also put in *sig), or -errno. A cancelled task kills the child.
RT_NOINLINE int64_t rt_wait(int64_t pid, int64_t *sig) {
  *sig = 0;
  int fd = os_child_open((pid_t)pid);
  if (fd >= 0) {
    for (;;) {
      rt_before_block();
      int n = os_child_wait(fd, 50);
      rt_after_block();
      if (n > 0) break;
      if (rt_cancelled()) kill((pid_t)pid, SIGKILL);
    }
    close(fd);
  }
  int status;
  pid_t r;
  rt_before_block();
  do r = waitpid((pid_t)pid, &status, 0);
  while (r < 0 && errno == EINTR);
  int err = errno;
  rt_after_block();
  if (r < 0) return -(int64_t)err;
  if (WIFSIGNALED(status)) {
    *sig = os_sig_std(WTERMSIG(status));
    return 128 + *sig;
  }
  return WEXITSTATUS(status);
}

int64_t rt_kill(int64_t pid, int64_t sig) { return kill((pid_t)pid, os_sig_native((int)sig)) < 0 ? -(int64_t)errno : 0; }

// ---- signals: masks have bit n for signal n in Linux's numbers ----

static _Atomic uint64_t pending;

// ThreadSanitizer's sigaction puts a handler off until the thread that got the
// signal makes a call it intercepts, and keeps the signal with the fiber that
// was running. A thread asleep in a futex makes no such call, and a task that
// ends takes the signal along. So glibc's own is called, by the name that isn't
// intercepted, and the handler then has to do without instrumentation: it may
// interrupt the sanitizer itself. (macOS has no such name. There only the task
// that ends before its next call can lose a signal, as idle threads wait in a
// call that is intercepted.)
#if defined(__SANITIZE_THREAD__) && defined(__GLIBC__)
#define RAW_HANDLER __attribute__((no_sanitize_thread))
#elif defined(__has_feature) && defined(__GLIBC__)
#if __has_feature(thread_sanitizer)
#define RAW_HANDLER __attribute__((disable_sanitizer_instrumentation))
#endif
#endif
#ifdef RAW_HANDLER
extern int __sigaction(int sig, const struct sigaction *sa, struct sigaction *old);
#define set_action __sigaction
#else
#define RAW_HANDLER
#define set_action sigaction
#endif

RAW_HANDLER static void on_signal(int sig) {
#if !defined(__linux__)  // where the numbers are the same: no call
  sig = os_sig_std(sig);
#endif
  atomic_fetch_or(&pending, (uint64_t)1 << sig);
}

static void set_handlers(uint64_t mask, void (*h)(int)) {
  for (int sig = 1; sig < 64; sig++) {
    int native = os_sig_native(sig);
    if (!(mask >> sig & 1) || native == SIGKILL || native == SIGSTOP || os_is_fault(native)) continue;
    struct sigaction sa = {0};
    sa.sa_handler = h;
    sa.sa_flags = SA_RESTART | SA_ONSTACK;  // rt_guard counts on it
    sigemptyset(&sa.sa_mask);
    set_action(native, &sa, NULL);
  }
}

void rt_signal_watch(uint64_t mask) { set_handlers(mask, on_signal); }
void rt_signal_ignore(uint64_t mask) { set_handlers(mask, SIG_IGN); }
void rt_signal_reset(uint64_t mask) { set_handlers(mask, SIG_DFL); }

int64_t rt_signal_take(uint64_t mask) {
  uint64_t got = atomic_load(&pending) & mask;
  if (!got) return 0;
  int sig = __builtin_ctzll(got);
  atomic_fetch_and(&pending, ~((uint64_t)1 << sig));
  return sig;
}
