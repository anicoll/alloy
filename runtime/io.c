// Files, buffered stdout, process environment and clocks.
// Everything that reads errno is noinline: glibc declares __errno_location
// const, so inlined code could reuse another thread's address after a switch.
#include "netpoll.h"
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

_Atomic bool rt_child_pipes;

#define OUT_CAP (64 * 1024)
static uint8_t out_buf[OUT_CAP];
static int64_t out_len;
static uint64_t out_lock;  // an rt_mutex word

static int64_t write_all(int32_t fd, const uint8_t *p, int64_t n) {
  int64_t done = 0;
  while (done < n) {
    ssize_t r = write(fd, p + done, (size_t)(n - done));
    if (r < 0) {
      if (errno == EINTR) continue;
      if (errno == EAGAIN) {
        sched_yield();
        continue;
      }
      return -(int64_t)errno;
    }
    done += r;
  }
  return done;
}

RT_NOINLINE int64_t rt_write(int32_t fd, const uint8_t *p, int64_t n) {
  rt_block_enter();  // a full pipe
  sigset_t pipes, old;
  bool guard = RT_UNLIKELY(atomic_load_explicit(&rt_child_pipes, memory_order_relaxed)) && fd > 2;
  if (guard) {
    // A child that has gone gives an error here, not a signal.
    sigemptyset(&pipes);
    sigaddset(&pipes, SIGPIPE);
    pthread_sigmask(SIG_BLOCK, &pipes, &old);
  }
  int64_t r = write_all(fd, p, n);
  if (guard) {
    if (r < 0) os_take_sigpipe();
    pthread_sigmask(SIG_SETMASK, &old, NULL);
  }
  rt_block_exit();
  return r;
}

// Atomic only for the unlocked look in rt_out_flush_waiting.
static inline void set_len(int64_t n) { __atomic_store_n(&out_len, n, __ATOMIC_RELAXED); }

static void flush_locked(void) {
  if (out_len) {
    rt_write(1, out_buf, out_len);
    set_len(0);
  }
}

static RT_NOINLINE void out_slow(const uint8_t *p, int64_t n) {
  flush_locked();
  if (n >= OUT_CAP / 2) {
    rt_write(1, p, n);
  } else {
    memcpy(out_buf, p, (size_t)n);
    set_len(n);
  }
}

static inline void out_put(const uint8_t *p, int64_t n) {
  if (RT_LIKELY(n <= OUT_CAP - out_len)) {
    memcpy(out_buf + out_len, p, (size_t)n);
    set_len(out_len + n);
  } else {
    out_slow(p, n);
  }
}

void rt_out_write(const uint8_t *p, int64_t n) {
  if (RT_LIKELY(!rt_mt)) {
    out_put(p, n);
    return;
  }
  rt_mutex_lock(&out_lock);
  out_put(p, n);
  rt_mutex_unlock(&out_lock);
}

void rt_out_flush(void) {
  if (!rt_mt) {
    flush_locked();
    return;
  }
  rt_mutex_lock(&out_lock);
  flush_locked();
  rt_mutex_unlock(&out_lock);
}

// Before a wait that may be long: what was printed should be seen.
void rt_out_flush_waiting(void) {
  if (__atomic_load_n(&out_len, __ATOMIC_RELAXED)) rt_out_flush();
}

// From a panic or the overflow handler: take the lock if it is free soon,
// flush either way. Never parks. Whoever came to wait for the lock meanwhile is
// only woken if the program goes on, as a signal handler couldn't.
void rt_out_flush_panic(bool goes_on) {
  _Atomic uint64_t *w = (_Atomic uint64_t *)&out_lock;
  for (int i = 0; i < 1000; i++) {
    uint64_t e = 0;
    if (atomic_compare_exchange_strong(w, &e, 1)) {
      flush_locked();
      if (goes_on) rt_mutex_release(w);
      else atomic_store(w, 0);
      return;
    }
    sched_yield();
  }
}

RT_NOINLINE int64_t rt_read(int32_t fd, uint8_t *p, int64_t n) {
  if (fd == 0 && isatty(0)) rt_out_flush();
  // Pipes, sockets and terminals park the task, where cancel can reach it.
  if (rt_mt) {
    int w = rt_io_read_ready(fd);
    if (w < 0) return w;
  }
  rt_before_block();
  ssize_t r;
  do r = read(fd, p, (size_t)n);
  while (r < 0 && errno == EINTR);
  int64_t res = r < 0 ? -(int64_t)errno : r;
  rt_after_block();
  return res;
}

// NUL-terminates a path into buf, or a heap copy when long.
static char *cpath(const uint8_t *p, int64_t n, char *buf, size_t cap) {
  if (memchr(p, 0, (size_t)n)) return NULL;
  char *s = (size_t)n < cap ? buf : malloc((size_t)n + 1);
  if (!s) rt_fatal("out of memory");
  memcpy(s, p, (size_t)n);
  s[n] = 0;
  return s;
}
#define WITH_PATH(how, var, path, len, expr)             \
  char buf_[512];                                        \
  char *var = cpath(path, len, buf_, sizeof buf_);       \
  if (!var) return -EINVAL;                              \
  int32_t rc_ = (expr) < 0 ? -errno : 0;                 \
  NOTE(how, var, rc_ == 0);                              \
  if (var != buf_) free(var)

RT_NOINLINE int32_t rt_open(const uint8_t *path, int64_t path_len, int32_t flags) {
  int f = flags == 0 ? O_RDONLY : flags == 1 ? O_WRONLY | O_CREAT | O_TRUNC : O_WRONLY | O_CREAT | O_APPEND;
  char buf[512];
  char *s = cpath(path, path_len, buf, sizeof buf);
  if (!s) return -EINVAL;
  rt_before_block();
  int fd;
  do fd = open(s, f | O_CLOEXEC, 0666);
  while (fd < 0 && errno == EINTR);
  int32_t r = fd < 0 ? -errno : fd;
  rt_after_block();
  NOTE(flags ? 'W' : 'R', s, r >= 0);
  if (s != buf) free(s);
  return r;
}

RT_NOINLINE int32_t rt_close(int32_t fd) {
  rt_io_forget(fd);
  return close(fd) < 0 ? -errno : 0;
}

int64_t rt_file_size(int32_t fd) {
  struct stat st;
  if (fstat(fd, &st) < 0 || !S_ISREG(st.st_mode)) return -1;
  return st.st_size;
}

RT_NOINLINE int32_t rt_remove(const uint8_t *path, int64_t path_len) {
  WITH_PATH('X', s, path, path_len, remove(s));
  return rc_;
}

// Two tests may both make sure that a directory is there, so making one is no
// change.
RT_NOINLINE int32_t rt_mkdir(const uint8_t *path, int64_t path_len) {
  WITH_PATH('R', s, path, path_len, mkdir(s, 0777));
  return rc_;
}

RT_NOINLINE int32_t rt_stat(const uint8_t *path, int64_t path_len, int64_t *size, int32_t *is_dir) {
  struct stat st;
  WITH_PATH('R', s, path, path_len, stat(s, &st));
  if (rc_ == 0) {
    *size = st.st_size;
    *is_dir = S_ISDIR(st.st_mode);
  }
  return rc_;
}

static int name_cmp(const void *a, const void *b) {
  return strcmp(*(char *const *)a + 1, *(char *const *)b + 1);
}

// entry_kind is 'd' for a directory, 'f' a regular file, 'l' a symbolic link
// and '?' anything else.
static char entry_kind(DIR *d, const struct dirent *e) {
  switch (e->d_type) {
    case DT_DIR: return 'd';
    case DT_REG: return 'f';
    case DT_LNK: return 'l';
    case DT_UNKNOWN: break; // some file systems don't tell
    default: return '?';
  }
  struct stat st;
  if (fstatat(dirfd(d), e->d_name, &st, AT_SYMLINK_NOFOLLOW) < 0) return '?';
  return S_ISDIR(st.st_mode) ? 'd' : S_ISREG(st.st_mode) ? 'f' : S_ISLNK(st.st_mode) ? 'l' : '?';
}

RT_NOINLINE int64_t rt_readdir(const uint8_t *path, int64_t path_len, uint8_t **out, int64_t *cap) {
  char buf[512];
  char *s = cpath(path, path_len, buf, sizeof buf);
  if (!s) return -EINVAL;
  rt_before_block();
  DIR *d = opendir(s);
  int err = errno;
  rt_after_block();
  NOTE('D', s, true);
  if (s != buf) free(s);
  if (!d) return -(int64_t)err;
  char **names = NULL;
  size_t n = 0, ncap = 0, total = 0;
  for (;;) {
    errno = 0;
    struct dirent *e = readdir(d);
    if (!e) break;
    if (!strcmp(e->d_name, ".") || !strcmp(e->d_name, "..")) continue;
    if (n == ncap) {
      ncap = ncap ? ncap * 2 : 16;
      names = realloc(names, ncap * sizeof *names);
      if (!names) rt_fatal("out of memory");
    }
    size_t l = strlen(e->d_name) + 1;
    if (!(names[n] = malloc(l + 1))) rt_fatal("out of memory");
    names[n][0] = entry_kind(d, e);
    memcpy(names[n] + 1, e->d_name, l);
    total += l + 1;
    n++;
  }
  err = errno;
  closedir(d);
  if (n) qsort(names, n, sizeof *names, name_cmp);
  uint8_t *o = rt_alloc((int64_t)total);
  size_t at = 0;
  for (size_t i = 0; i < n; i++) {
    size_t l = strlen(names[i]) + 1;
    memcpy(o + at, names[i], l);
    at += l;
    free(names[i]);
  }
  free(names);
  if (err) {
    rt_free(o, (int64_t)total);
    return -(int64_t)err;
  }
  *out = o;
  *cap = (int64_t)total;
  return (int64_t)total;
}

int32_t rt_isatty(int32_t fd) { return isatty(fd); }

static int g_argc;
static char **g_argv;
void rt_set_args(int argc, char **argv) {
  g_argc = argc;
  g_argv = argv;
}
int64_t rt_argc(void) { return g_argc; }
const uint8_t *rt_argv(int64_t i, int64_t *len) {
  if (i < 0 || i >= g_argc) {
    *len = 0;
    return (const uint8_t *)"";
  }
  *len = (int64_t)strlen(g_argv[i]);
  return (const uint8_t *)g_argv[i];
}

const uint8_t *rt_getenv(const uint8_t *name, int64_t name_len, int64_t *len) {
  char buf[256];
  char *s = cpath(name, name_len, buf, sizeof buf);
  const char *v = s ? getenv(s) : NULL;
  if (s && s != buf) free(s);
  *len = v ? (int64_t)strlen(v) : 0;
  return (const uint8_t *)v;
}

RT_NOINLINE int64_t rt_strerror(int32_t err, uint8_t *buf, int64_t cap) {
  if (err < 0) err = -err;
  char tmp[256];
  const char *s = os_strerror(err, tmp, sizeof tmp);
  int64_t n = (int64_t)strlen(s);
  if (n > cap) n = cap;
  memcpy(buf, s, (size_t)n);
  return n;
}

int64_t rt_now_ns(void) {
  struct timespec ts;
  clock_gettime(CLOCK_REALTIME, &ts);
  return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}
int64_t rt_mono_ns(void) { return os_mono_ns(); }

// rt_keep is testing.Keep: what p points to counts as read, so that a
// benchmark's work is not optimised away. After link time inlining only the
// barrier is left.
void rt_keep(const void *p) { __asm__ volatile("" : : "r"(p) : "memory"); }

// rt_ct_equal is hmac.Equal. The empty asm makes the compiler take the
// difference so far for unknown in every round, so it can't stop early.
bool rt_ct_equal(const uint8_t *a, const uint8_t *b, int64_t n) {
  uint64_t diff = 0, x, y;
  int64_t i = 0;
  for (; n - i >= 8; i += 8) {
    memcpy(&x, a + i, 8);
    memcpy(&y, b + i, 8);
    diff |= x ^ y;
    __asm__ volatile("" : "+r"(diff));
  }
  for (; i < n; i++) {
    diff |= (uint64_t)(a[i] ^ b[i]);
    __asm__ volatile("" : "+r"(diff));
  }
  return diff == 0;
}
