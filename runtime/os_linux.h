// See os.h.
#include <errno.h>
#include <fcntl.h>
#include <linux/futex.h>
#include <poll.h>
#include <pthread.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <sys/eventfd.h>
#include <sys/mman.h>
#include <sys/sendfile.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <time.h>
#include <unistd.h>

#define OS_REALTIME_COARSE CLOCK_REALTIME_COARSE
#define OS_NOSIGNAL MSG_NOSIGNAL  // for send
#define OS_SPAWN_FLAGS 0

static inline int64_t os_mono_ns(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (int64_t)ts.tv_sec * 1000000000 + ts.tv_nsec;
}

// Sleeps while *w is val, until the deadline (os_mono_ns; INT64_MAX is none).
// It may return early.
static inline void os_futex_wait(_Atomic uint32_t *w, uint32_t val, int64_t deadline) {
  struct timespec ts, *tp = NULL;
  if (deadline != INT64_MAX) {
    ts.tv_sec = deadline / 1000000000;
    ts.tv_nsec = deadline % 1000000000;
    tp = &ts;  // absolute, CLOCK_MONOTONIC
  }
  syscall(SYS_futex, w, FUTEX_WAIT_BITSET_PRIVATE, val, tp, NULL, FUTEX_BITSET_MATCH_ANY);
}
// *w has been changed.
static inline void os_futex_wake(_Atomic uint32_t *w) {
  syscall(SYS_futex, w, FUTEX_WAKE_PRIVATE, 1, NULL, NULL, 0);
}

static inline int os_cpu_count(void) {
  cpu_set_t set;
  if (sched_getaffinity(0, sizeof set, &set) == 0) {
    int n = CPU_COUNT(&set);
    if (n > 0) return n;
  }
  long n = sysconf(_SC_NPROCESSORS_ONLN);
  return n > 0 ? (int)n : 1;
}

// The pages may be taken back; what was in them is no longer needed.
static inline void os_discard(void *p, size_t n) { madvise(p, n, MADV_DONTNEED); }

#ifndef MADV_NOHUGEPAGE
#define MADV_NOHUGEPAGE 42
#endif

// Ask for small pages on a fresh mapping, before anything touches it: a
// blocked task holds about 200 bytes, and multi-size THP would otherwise
// back that with a 16 KiB block. The result is ignored: a kernel without
// THP answers EINVAL and nothing is lost.
static inline void os_no_hugepage(void *p, size_t n) { madvise(p, n, MADV_NOHUGEPAGE); }

// How many mappings the process may have.
static inline long os_max_maps(void) {
  long maps = 65530;
  int fd = open("/proc/sys/vm/max_map_count", O_RDONLY);
  if (fd >= 0) {
    char b[32] = {0};
    if (read(fd, b, sizeof b - 1) > 0 && atol(b) > 0) maps = atol(b);
    close(fd);
  }
  return maps;
}

// The kernel's name for signals and flags of open, from and to Linux's numbers,
// which std has.
static inline int os_sig_native(int sig) { return sig; }
static inline int os_sig_std(int sig) { return sig; }
static inline int os_open_flags(int64_t flags) { return (int)flags; }

// Whether a crash handler must stay in place.
static inline bool os_is_fault(int sig) { return sig == SIGSEGV; }

// Takes a SIGPIPE that is pending while blocked.
static inline void os_take_sigpipe(void) {
  sigset_t pipes;
  sigemptyset(&pipes);
  sigaddset(&pipes, SIGPIPE);
  struct timespec zero = {0, 0};
  while (sigtimedwait(&pipes, NULL, &zero) == SIGPIPE) {
  }
}

static inline const char *os_strerror(int err, char *buf, size_t n) { return strerror_r(err, buf, n); }
static inline int64_t os_mtime_ns(const struct stat *st) {
  return (int64_t)st->st_mtim.tv_sec * 1000000000 + st->st_mtim.tv_nsec;
}

// Copies to the end of from, inside the kernel if it can. Less than 0 with
// errno EINVAL: not for these files.
static inline ssize_t os_copy(int to, int from) { return sendfile(to, from, NULL, 1 << 30); }

// ---- descriptors that children don't inherit ----

static inline int os_pipe(int fd[2]) { return pipe2(fd, O_CLOEXEC); }
static inline int os_socket(int family, int type) {
  return socket(family, type | SOCK_NONBLOCK | SOCK_CLOEXEC, 0);
}
static inline int os_accept(int fd) { return accept4(fd, NULL, NULL, SOCK_NONBLOCK | SOCK_CLOEXEC); }

static inline int os_listen(int fd) { return listen(fd, SOMAXCONN); }
// Ends listening and refuses who wants to connect: accept gives EINVAL.
static inline void os_unlisten(int fd) { shutdown(fd, SHUT_RD); }

// Something to wait for that another thread signals: fd[0] becomes readable
// when 8 bytes are written to fd[1]. They may be the same.
static inline int os_event(int fd[2]) { return fd[0] = fd[1] = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC); }
static inline void os_event_close(int fd[2]) { close(fd[0]); }

// ---- children ----

static inline int os_spawn_chdir(posix_spawn_file_actions_t *fa, const char *dir) {
  return posix_spawn_file_actions_addchdir_np(fa, dir);
}
static inline void os_spawn_inherit(posix_spawn_file_actions_t *fa, int fd) { (void)fa, (void)fd; }

// A descriptor for waiting for a child's end, or -1: then waitpid will do.
static inline int os_child_open(pid_t pid) { return (int)syscall(SYS_pidfd_open, pid, 0); }
// Above 0 once it has ended.
static inline int os_child_wait(int fd, int ms) {
  struct pollfd p = {fd, POLLIN, 0};
  return poll(&p, 1, ms);
}
