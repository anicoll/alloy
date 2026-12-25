// The poller's system half on macOS. Included by netpoll.c only;
// netpoll_epoll.h describes each function.
#include <sys/event.h>

static int kq = -1, wakefd[2];

static void poll_open(void) {
  kq = kqueue();
  // The wake-up is level triggered, so only the poller that takes it ends it.
  // EVFILT_USER can't do that.
  struct kevent e;
  if (kq >= 0 && fcntl(kq, F_SETFD, FD_CLOEXEC) == 0 && os_event(wakefd) == 0) {
    EV_SET(&e, wakefd[0], EVFILT_READ, EV_ADD, 0, 0, (void *)WAKE_KEY);
    if (kevent(kq, &e, 1, NULL, 0, NULL) == 0) return;
  }
  rt_panic_msg("cannot create a kqueue");
}

// Each direction is a filter of its own, and a pipe has only one.
#define DIR_BIT(dir) (1 << (dir))

static inline int poll_add(int fd, int dir, uint64_t key) {
  struct kevent e;
  EV_SET(&e, fd, dir ? EVFILT_WRITE : EVFILT_READ, EV_ADD | EV_CLEAR, 0, 0, (void *)key);
  return kevent(kq, &e, 1, NULL, 0, NULL) == 0 ? 0 : errno;
}

static inline int poll_refused(int err, int64_t deadline) {
  if (err == EBADF || err == ENOENT) return -EBADF;
  if (err == ENOMEM) return -err;
  if (err == EPIPE) return 0;  // the other end has gone: trying again says so
  // Some devices can't be watched. Have another look in a while.
  int64_t next = rt_deadline(5000000);
  if (deadline && deadline <= rt_timer_clock()) return -ETIMEDOUT;
  return rt_sleep_until(deadline && deadline < next ? deadline : next) ? 0 : -ECANCELED;
}

static inline void poll_del(int fd) {
  struct kevent e;
  for (int dir = 0; dir < 2; dir++) {  // one that isn't there does no harm
    EV_SET(&e, fd, dir ? EVFILT_WRITE : EVFILT_READ, EV_DELETE, 0, 0, NULL);
    kevent(kq, &e, 1, NULL, 0, NULL);
  }
}

static inline int poll_events(rt_poll_event *ev, int64_t left) {
  struct timespec ts = {.tv_sec = left / 1000000000, .tv_nsec = left % 1000000000};
  return kevent(kq, NULL, 0, ev, RT_POLL_EVENTS, left < 0 ? NULL : &ts);
}

static inline uint64_t event_key(const rt_poll_event *e) { return (uint64_t)e->udata; }
static inline bool event_reads(const rt_poll_event *e) { return e->filter == EVFILT_READ; }
static inline bool event_writes(const rt_poll_event *e) { return e->filter == EVFILT_WRITE; }

static inline void poll_wake(void) {
  uint64_t one = 1;
  if (write(wakefd[1], &one, sizeof one) < 0) {  // full: there is a wake-up already
  }
}
static inline void poll_woken(void) {
  char b[256];
  while (read(wakefd[0], b, sizeof b) == sizeof b) {
  }
}
