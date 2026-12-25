// Waiting for file descriptors. Each one is registered once, edge triggered,
// the first time a task has to wait for it; an event bumps a sequence number
// and wakes every task waiting for that direction, which then try again.
// Descriptor records are never freed, so a late event can't touch freed memory,
// and a generation number discards events for a closed descriptor.
//
// A program that never starts a task has no scheduler to hand back to, so it
// waits in poll() and never creates an epoll instance.
#include "netpoll.h"
#include <errno.h>
#include <poll.h>
#include <pthread.h>
#include <stdlib.h>
#include <sys/eventfd.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <time.h>
#include <unistd.h>

#define CHUNK 1024
#define CHUNKS 4096
#define WAKE_KEY UINT64_MAX
enum { K_UNKNOWN, K_POLLABLE, K_PLAIN };

typedef struct io_waiter {
  struct io_waiter *next, *prev;
  rt_task *task;
  bool queued;
} io_waiter;

typedef struct {
  rt_spin lock;
  uint32_t gen;
  _Atomic uint32_t seq[2];
  _Atomic uint8_t kind;  // for rt_io_read_ready
  bool registered;
  io_waiter *waiting[2];
} io_desc;

_Atomic int64_t rt_poll_waiters;
static _Atomic(io_desc *) chunks[CHUNKS];
static int epfd = -1, wakefd = -1;
static pthread_once_t once = PTHREAD_ONCE_INIT;

static io_desc *desc_of(int fd, bool make) {
  if ((unsigned)fd >= CHUNK * CHUNKS) return NULL;
  io_desc *c = atomic_load_explicit(&chunks[fd / CHUNK], memory_order_acquire);
  if (!c) {
    if (!make) return NULL;
    c = calloc(CHUNK, sizeof *c);
    if (!c) rt_panic_msg("out of memory");
    io_desc *none = NULL;
    if (!atomic_compare_exchange_strong(&chunks[fd / CHUNK], &none, c)) {
      free(c);
      c = none;
    }
  }
  return &c[fd % CHUNK];
}

static void poll_init(void) {
  epfd = epoll_create1(EPOLL_CLOEXEC);
  wakefd = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
  struct epoll_event e = {.events = EPOLLIN, .data.u64 = WAKE_KEY};
  if (epfd < 0 || wakefd < 0 || epoll_ctl(epfd, EPOLL_CTL_ADD, wakefd, &e) != 0)
    rt_panic_msg("cannot create an epoll instance");
}

uint32_t rt_io_seq(int fd, int dir) {
  io_desc *d = desc_of(fd, true);
  return d ? atomic_load_explicit(&d->seq[dir], memory_order_acquire) : 0;
}

static void unlink_io(io_desc *d, int dir, io_waiter *w) {
  if (w->prev) w->prev->next = w->next;
  else d->waiting[dir] = w->next;
  if (w->next) w->next->prev = w->prev;
  w->queued = false;
}

// No scheduler: the thread may as well sleep in the kernel.
static int wait_alone(int fd, int dir, int64_t deadline) {
  struct pollfd p = {.fd = fd, .events = dir ? POLLOUT : POLLIN};
  for (;;) {
    if (rt_cancelled()) return -ECANCELED;
    int ms = -1;
    if (deadline) {
      int64_t left = deadline - rt_mono_ns();
      if (left <= 0) return -ETIMEDOUT;
      left = (left + 999999) / 1000000;
      ms = left > 1000000000 ? 1000000000 : (int)left;
    }
    int r = poll(&p, 1, ms);
    if (r > 0) return 0;
    if (r < 0 && errno != EINTR) return -errno;
  }
}

RT_NOINLINE int rt_io_wait(int fd, int dir, uint32_t seq, int64_t deadline) {
  if (!rt_mt) return wait_alone(fd, dir, deadline);
  io_desc *d = desc_of(fd, true);
  if (!d) return -EBADF;
  pthread_once(&once, poll_init);
  rt_task *t = rt_current();
  io_waiter w = {.task = t};
  rt_spin_lock(&d->lock);
  if (!d->registered) {
    struct epoll_event e = {.events = EPOLLIN | EPOLLOUT | EPOLLRDHUP | EPOLLET,
                            .data.u64 = (uint32_t)fd | (uint64_t)d->gen << 32};
    if (epoll_ctl(epfd, EPOLL_CTL_ADD, fd, &e) != 0 &&
        (errno != EEXIST || epoll_ctl(epfd, EPOLL_CTL_MOD, fd, &e) != 0)) {
      int err = errno;
      rt_spin_unlock(&d->lock);
      return err == EPERM ? 0 : -err;  // a regular file is always ready
    }
    d->registered = true;
  }
  if (atomic_load_explicit(&d->seq[dir], memory_order_relaxed) != seq) {
    rt_spin_unlock(&d->lock);
    return 0;
  }
  if (deadline && deadline <= rt_timer_clock()) {
    rt_spin_unlock(&d->lock);
    return -ETIMEDOUT;
  }
  if (!rt_prepare_cancellable(t)) {
    rt_spin_unlock(&d->lock);
    return -ECANCELED;
  }
  atomic_fetch_add(&rt_poll_waiters, 1);
  w.next = d->waiting[dir];
  if (w.next) w.next->prev = &w;
  d->waiting[dir] = &w;
  w.queued = true;
  uint32_t gen = d->gen;
  rt_spin_unlock(&d->lock);
  if (deadline) rt_timer_arm(t, deadline);
  rt_park(t);
  if (deadline) rt_timer_disarm(t);
  rt_spin_lock(&d->lock);
  if (w.queued) unlink_io(d, dir, &w);
  bool closed = d->gen != gen;
  bool moved = atomic_load_explicit(&d->seq[dir], memory_order_relaxed) != seq;
  rt_spin_unlock(&d->lock);
  atomic_fetch_sub(&rt_poll_waiters, 1);
  bool cancelled = atomic_load(rt_wake_word(t)) == RT_CANCELLED;
  atomic_store_explicit(rt_wake_word(t), RT_RUNNING, memory_order_relaxed);
  if (closed) return -EBADF;
  if (cancelled) return -ECANCELED;
  if (!moved && deadline) return -ETIMEDOUT;
  return 0;
}

// Called with d locked.
static int wake_dir(io_desc *d, int dir, void (*ready)(rt_task *, void *), void *ctx) {
  atomic_fetch_add_explicit(&d->seq[dir], 1, memory_order_release);
  int n = 0;
  io_waiter *w;
  while ((w = d->waiting[dir])) {
    rt_task *t = w->task;
    unlink_io(d, dir, w);
    if (rt_claim(t)) {
      ready(t, ctx);
      n++;
    }
  }
  return n;
}

static void ready_now(rt_task *t, void *ctx) {
  (void)ctx;
  rt_ready(t);
}

void rt_io_forget(int fd) {
  io_desc *d = desc_of(fd, false);
  if (!d) return;
  rt_spin_lock(&d->lock);
  atomic_store_explicit(&d->kind, K_UNKNOWN, memory_order_relaxed);
  d->gen++;
  if (d->registered) {
    struct epoll_event e = {0};
    epoll_ctl(epfd, EPOLL_CTL_DEL, fd, &e);
    d->registered = false;
    wake_dir(d, 0, ready_now, NULL);
    wake_dir(d, 1, ready_now, NULL);
  }
  rt_spin_unlock(&d->lock);
}

int rt_poll_wait(struct epoll_event *ev, int64_t deadline) {
  int n;
  if (deadline == 0) {
    n = epoll_wait(epfd, ev, RT_POLL_EVENTS, 0);
  } else {
    int64_t left = -1;
    if (deadline != INT64_MAX) {
      left = deadline - rt_mono_ns();
      if (left < 0) left = 0;
    }
    n = -1;
#ifdef SYS_epoll_pwait2
    static _Atomic bool no_pwait2;
    if (!atomic_load_explicit(&no_pwait2, memory_order_relaxed)) {
      struct timespec ts = {.tv_sec = left / 1000000000, .tv_nsec = left % 1000000000};
      n = (int)syscall(SYS_epoll_pwait2, epfd, ev, RT_POLL_EVENTS, left < 0 ? NULL : &ts, NULL, 0);
      if (n < 0 && errno == ENOSYS) atomic_store(&no_pwait2, true);
      else if (n < 0) return 0;
    }
#endif
    if (n < 0) {
      int64_t ms = left < 0 ? -1 : (left + 999999) / 1000000;
      n = epoll_wait(epfd, ev, RT_POLL_EVENTS, ms > 1000000000 ? 1000000000 : (int)ms);
    }
    for (int i = 0; i < n; i++)
      if (ev[i].data.u64 == WAKE_KEY) {
        uint64_t x;
        if (read(wakefd, &x, sizeof x) < 0) {
        }
      }
  }
  return n < 0 ? 0 : n;
}

int rt_poll_dispatch(const struct epoll_event *ev, int n, void (*ready)(rt_task *, void *), void *ctx) {
  int woken = 0;
  for (int i = 0; i < n; i++) {
    uint64_t key = ev[i].data.u64;
    if (key == WAKE_KEY) continue;
    io_desc *d = desc_of((int)(uint32_t)key, false);
    if (!d) continue;
    uint32_t m = ev[i].events;
    rt_spin_lock(&d->lock);
    if (d->gen == (uint32_t)(key >> 32)) {
      if (m & (EPOLLIN | EPOLLRDHUP | EPOLLHUP | EPOLLERR)) woken += wake_dir(d, 0, ready, ctx);
      if (m & (EPOLLOUT | EPOLLHUP | EPOLLERR)) woken += wake_dir(d, 1, ready, ctx);
    }
    rt_spin_unlock(&d->lock);
  }
  return woken;
}

void rt_poll_break(void) {
  uint64_t one = 1;
  if (write(wakefd, &one, sizeof one) < 0) {
  }
}

RT_NOINLINE int rt_io_read_ready(int fd) {
  io_desc *d = desc_of(fd, true);
  if (!d) return 0;
  uint8_t kind = atomic_load_explicit(&d->kind, memory_order_relaxed);
  if (kind == K_UNKNOWN) {
    struct stat st;
    kind = K_PLAIN;
    if (fstat(fd, &st) == 0 && (S_ISFIFO(st.st_mode) || S_ISSOCK(st.st_mode) || S_ISCHR(st.st_mode)))
      kind = K_POLLABLE;
    atomic_store_explicit(&d->kind, kind, memory_order_relaxed);
  }
  if (kind != K_POLLABLE) return 0;
  for (;;) {
    uint32_t seq = rt_io_seq(fd, 0);
    struct pollfd p = {.fd = fd, .events = POLLIN};
    if (poll(&p, 1, 0) != 0) return 0;  // readable, hung up or not pollable
    int r = rt_io_wait(fd, 0, seq, 0);
    if (r < 0) return r;
  }
}
