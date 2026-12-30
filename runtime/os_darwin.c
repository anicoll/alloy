// The larger functions of os_darwin.h.
#include "rt_internal.h"
#if defined(__APPLE__)

// ---- futex ----
// A word is waited for in the bucket its address hashes to. The public
// equivalent, os_sync_wait_on_address, needs macOS 14.4.

static struct bucket {
  _Alignas(128) pthread_mutex_t mu;
  pthread_cond_t cv;
} buckets[64] = {[0 ... 63] = {PTHREAD_MUTEX_INITIALIZER, PTHREAD_COND_INITIALIZER}};

static struct bucket *bucket_of(_Atomic uint32_t *w) {
  return &buckets[((uint64_t)(uintptr_t)w * 0x9e3779b97f4a7c15u) >> 58];
}

void os_futex_wait(_Atomic uint32_t *w, uint32_t val, int64_t deadline) {
  struct bucket *b = bucket_of(w);
  pthread_mutex_lock(&b->mu);
  // The waker changes the word first and then takes the lock, so it is seen
  // here or its broadcast is.
  if (atomic_load(w) == val) {
    if (deadline == INT64_MAX) {
      pthread_cond_wait(&b->cv, &b->mu);
    } else {
      int64_t left = deadline - os_mono_ns();
      if (left > 0) {
        struct timespec ts = {.tv_sec = left / 1000000000, .tv_nsec = left % 1000000000};
        pthread_cond_timedwait_relative_np(&b->cv, &b->mu, &ts);
      }
    }
  }
  pthread_mutex_unlock(&b->mu);
}

void os_futex_wake(_Atomic uint32_t *w) {
  struct bucket *b = bucket_of(w);
  pthread_mutex_lock(&b->mu);
  pthread_cond_broadcast(&b->cv);  // others may share the bucket
  pthread_mutex_unlock(&b->mu);
}

// ---- numbers ----

// Pairs {Linux's, ours} of the signals that differ. The second half gives those
// that only one side has a number too, so that the mapping is one to one.
static const uint8_t sigs[][2] = {
    {7, SIGBUS}, {10, SIGUSR1}, {12, SIGUSR2}, {17, SIGCHLD}, {18, SIGCONT}, {19, SIGSTOP},
    {20, SIGTSTP}, {23, SIGURG}, {29, SIGIO}, {31, SIGSYS},
    {16, SIGEMT}, {30, SIGINFO}};

int os_sig_native(int sig) {
  for (size_t i = 0; i < sizeof sigs / sizeof *sigs; i++)
    if (sigs[i][0] == sig) return sigs[i][1];
  return sig;
}
int os_sig_std(int sig) {
  for (size_t i = 0; i < sizeof sigs / sizeof *sigs; i++)
    if (sigs[i][1] == sig) return sigs[i][0];
  return sig;
}

int os_open_flags(int64_t flags) {  // std/os has these
  int f = (int)flags & O_ACCMODE;
  if (flags & 64) f |= O_CREAT;
  if (flags & 128) f |= O_EXCL;
  if (flags & 512) f |= O_TRUNC;
  if (flags & 1024) f |= O_APPEND;
  return f;
}

// ---- descriptors ----

static int prepare(int fd, bool nonblock) {
  if (fcntl(fd, F_SETFD, FD_CLOEXEC) != 0) return -1;
  return nonblock ? fcntl(fd, F_SETFL, fcntl(fd, F_GETFL) | O_NONBLOCK) : 0;
}

static int prepare_pair(int fd[2], bool nonblock) {
  if (pipe(fd) != 0) {
    fd[0] = fd[1] = -1;
    return -1;
  }
  if (prepare(fd[0], nonblock) == 0 && prepare(fd[1], nonblock) == 0) return 0;
  int e = errno;
  close(fd[0]);
  close(fd[1]);
  fd[0] = fd[1] = -1;
  errno = e;
  return -1;
}

int os_pipe(int fd[2]) { return prepare_pair(fd, false); }
int os_event(int fd[2]) { return prepare_pair(fd, true); }

static int prepare_socket(int fd) {
  if (fd < 0) return fd;
  int one = 1;
  setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &one, sizeof one);
  if (prepare(fd, true) == 0) return fd;
  int e = errno;
  close(fd);
  errno = e;
  return -1;
}
int os_socket(int family, int type) { return prepare_socket(socket(family, type, 0)); }
int os_accept(int fd) { return prepare_socket(accept(fd, NULL, NULL)); }

// shutdown does nothing to a listener here. Its descriptor is made another name
// of a socket that doesn't listen, which closes the listener. That socket exists
// from the first listen on, because by the end there may be no descriptor left.
static int deaf = -1;

int os_listen(int fd) {
  static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
  pthread_mutex_lock(&mu);
  if (deaf < 0) deaf = os_socket(AF_UNIX, SOCK_STREAM);
  bool ok = deaf >= 0;
  pthread_mutex_unlock(&mu);
  return ok ? listen(fd, SOMAXCONN) : -1;
}

void os_unlisten(int fd) {
  if (dup2(deaf, fd) == fd) fcntl(fd, F_SETFD, FD_CLOEXEC);
}

// ---- children ----

int os_child_open(pid_t pid) {
  int kq = kqueue();
  if (kq < 0) return -1;
  struct kevent e;
  EV_SET(&e, pid, EVFILT_PROC, EV_ADD, NOTE_EXIT, 0, NULL);
  // This fails if it has ended already, and waitpid won't wait then.
  if (fcntl(kq, F_SETFD, FD_CLOEXEC) == 0 && kevent(kq, &e, 1, NULL, 0, NULL) == 0) return kq;
  close(kq);
  return -1;
}

int os_child_wait(int fd, int ms) {
  struct kevent e;
  struct timespec ts = {.tv_sec = ms / 1000, .tv_nsec = ms % 1000 * 1000000};
  return kevent(fd, NULL, 0, &e, 1, &ts);
}

// ---- memrchr ----

// Darwin libc has no memrchr. strings.LastIndexByte scans through it, so
// macOS links this word-at-a-time backward scan instead. Other targets
// keep their libc memrchr: this file is empty there. Fuzz-checked against
// glibc memrchr over random buffers plus every length and hit offset
// to 40 bytes.
void *memrchr(const void *s, int c, size_t n) {
  const unsigned char *p = (const unsigned char *)s;
  unsigned char ch = (unsigned char)c;
  uint64_t pat = (uint64_t)ch * 0x0101010101010101ULL;
  while (n >= 8) {
    uint64_t w;
    __builtin_memcpy(&w, p + n - 8, 8);
    uint64_t x = w ^ pat;
    uint64_t hit = (x - 0x0101010101010101ULL) & ~x & 0x8080808080808080ULL;
    if (hit) {
      for (size_t i = n; i > n - 8; i--) {
        if (p[i - 1] == ch) return (void *)(p + i - 1);
      }
    }
    n -= 8;
  }
  for (size_t i = n; i > 0; i--) {
    if (p[i - 1] == ch) return (void *)(p + i - 1);
  }
  return NULL;
}
#else
typedef int not_empty;  // ISO C wants something here
#endif
