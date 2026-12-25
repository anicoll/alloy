// The poller's system half on Linux. Included by netpoll.c only.
#include <sys/epoll.h>
#include <sys/eventfd.h>
#include <sys/syscall.h>

static int epfd = -1, wakefd = -1;

static void poll_open(void) {
  epfd = epoll_create1(EPOLL_CLOEXEC);
  wakefd = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
  struct epoll_event e = {.events = EPOLLIN, .data.u64 = WAKE_KEY};
  if (epfd < 0 || wakefd < 0 || epoll_ctl(epfd, EPOLL_CTL_ADD, wakefd, &e) != 0)
    rt_panic_msg("cannot create an epoll instance");
}

// Both directions are registered at once.
#define DIR_BIT(dir) 1

// Registers fd for the direction, edge triggered. 0 or errno.
static inline int poll_add(int fd, int dir, uint64_t key) {
  (void)dir;
  struct epoll_event e = {.events = EPOLLIN | EPOLLOUT | EPOLLRDHUP | EPOLLET, .data.u64 = key};
  if (epoll_ctl(epfd, EPOLL_CTL_ADD, fd, &e) != 0 &&
      (errno != EEXIST || epoll_ctl(epfd, EPOLL_CTL_MOD, fd, &e) != 0))
    return errno;
  return 0;
}

// The answer to a task that wants to wait for what poll_add refused.
static inline int poll_refused(int err, int64_t deadline) {
  (void)deadline;
  return err == EPERM ? 0 : -err;  // a regular file is always ready
}

static inline void poll_del(int fd) {
  struct epoll_event e = {0};
  epoll_ctl(epfd, EPOLL_CTL_DEL, fd, &e);
}

// Waits at most left ns; below 0 is for ever. Below 0: nothing came.
static inline int poll_events(rt_poll_event *ev, int64_t left) {
  if (left == 0) return epoll_wait(epfd, ev, RT_POLL_EVENTS, 0);
#ifdef SYS_epoll_pwait2
  static _Atomic bool no_pwait2;
  if (!atomic_load_explicit(&no_pwait2, memory_order_relaxed)) {
    struct timespec ts = {.tv_sec = left / 1000000000, .tv_nsec = left % 1000000000};
    int n = (int)syscall(SYS_epoll_pwait2, epfd, ev, RT_POLL_EVENTS, left < 0 ? NULL : &ts, NULL, 0);
    if (n >= 0 || errno != ENOSYS) return n;
    atomic_store(&no_pwait2, true);
  }
#endif
  int64_t ms = left < 0 ? -1 : (left + 999999) / 1000000;
  return epoll_wait(epfd, ev, RT_POLL_EVENTS, ms > 1000000000 ? 1000000000 : (int)ms);
}

static inline uint64_t event_key(const rt_poll_event *e) { return e->data.u64; }
static inline bool event_reads(const rt_poll_event *e) {
  return e->events & (EPOLLIN | EPOLLRDHUP | EPOLLHUP | EPOLLERR);
}
static inline bool event_writes(const rt_poll_event *e) {
  return e->events & (EPOLLOUT | EPOLLHUP | EPOLLERR);
}

// poll_wake makes every poll_events return WAKE_KEY until poll_woken.
static inline void poll_wake(void) {
  uint64_t one = 1;
  if (write(wakefd, &one, sizeof one) < 0) {
  }
}
static inline void poll_woken(void) {
  uint64_t x;
  if (read(wakefd, &x, sizeof x) < 0) {
  }
}
