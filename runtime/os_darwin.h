// See os.h; os_linux.h describes each function.
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <pthread.h>
#include <signal.h>
#include <spawn.h>
#include <stdlib.h>
#include <sys/event.h>
#include <sys/mman.h>
#include <sys/random.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>
#include <xlocale.h>

#define OS_REALTIME_COARSE CLOCK_REALTIME
#define OS_NOSIGNAL 0  // os_socket and os_accept set SO_NOSIGPIPE
// There is no pipe2 or accept4, so a descriptor can lack its close-on-exec flag
// for a moment. This way a child gets only what the file actions name.
#define OS_SPAWN_FLAGS POSIX_SPAWN_CLOEXEC_DEFAULT

static inline int64_t os_mono_ns(void) { return (int64_t)clock_gettime_nsec_np(CLOCK_UPTIME_RAW); }

RT_HIDDEN void os_futex_wait(_Atomic uint32_t *w, uint32_t val, int64_t deadline);
RT_HIDDEN void os_futex_wake(_Atomic uint32_t *w);

static inline int os_cpu_count(void) {
  long n = sysconf(_SC_NPROCESSORS_ONLN);
  return n > 0 ? (int)n : 1;
}

static inline void os_discard(void *p, size_t n) { madvise(p, n, MADV_FREE); }
// There is no MADV_NOHUGEPAGE here; a hardware page is the least a task
// can hold anyway.
static inline void os_no_hugepage(void *p, size_t n) { (void)p; (void)n; }
static inline long os_max_maps(void) { return LONG_MAX; }

RT_HIDDEN int os_sig_native(int sig);
RT_HIDDEN int os_sig_std(int sig);
RT_HIDDEN int os_open_flags(int64_t flags);
// A hit on a guard page is a bus error here.
static inline bool os_is_fault(int sig) { return sig == SIGSEGV || sig == SIGBUS; }

static inline void os_take_sigpipe(void) {
  sigset_t pipes, now;
  sigemptyset(&pipes);
  sigaddset(&pipes, SIGPIPE);
  int sig;
  while (sigpending(&now) == 0 && sigismember(&now, SIGPIPE) == 1 && sigwait(&pipes, &sig) == 0) {
  }
}

static inline const char *os_strerror(int err, char *buf, size_t n) {
  strerror_r(err, buf, n);  // the POSIX one; for an unknown error it still fills buf
  return buf;
}
static inline int64_t os_mtime_ns(const struct stat *st) {
  return (int64_t)st->st_mtimespec.tv_sec * 1000000000 + st->st_mtimespec.tv_nsec;
}

static inline ssize_t os_copy(int to, int from) {  // sendfile is for sockets only
  (void)to, (void)from;
  errno = EINVAL;
  return -1;
}

RT_HIDDEN int os_pipe(int fd[2]);
RT_HIDDEN int os_socket(int family, int type);
RT_HIDDEN int os_accept(int fd);
RT_HIDDEN int os_listen(int fd);
RT_HIDDEN void os_unlisten(int fd);
RT_HIDDEN int os_event(int fd[2]);
static inline void os_event_close(int fd[2]) {
  close(fd[0]);
  close(fd[1]);
}

static inline int os_spawn_chdir(posix_spawn_file_actions_t *fa, const char *dir) {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"  // the new name needs macOS 26
  return posix_spawn_file_actions_addchdir_np(fa, dir);
#pragma clang diagnostic pop
}
static inline void os_spawn_inherit(posix_spawn_file_actions_t *fa, int fd) {
  if (fcntl(fd, F_GETFD) >= 0) posix_spawn_file_actions_addinherit_np(fa, fd);
}
RT_HIDDEN int os_child_open(pid_t pid);
RT_HIDDEN int os_child_wait(int fd, int ms);
