// The poller: sched.c drives it, netpoll.c implements it.
#ifndef ALLOY_NETPOLL_H
#define ALLOY_NETPOLL_H
#include "rt_internal.h"
#if defined(__linux__)
#include <sys/epoll.h>
typedef struct epoll_event rt_poll_event;
#else
#include <sys/event.h>
typedef struct kevent rt_poll_event;
#endif

#define RT_POLL_EVENTS 128

// Tasks parked for a file descriptor. While there are any, nobody calls it a
// deadlock and someone has to watch them.
extern RT_HIDDEN _Atomic int64_t rt_poll_waiters;

// Waits until the deadline (rt_mono_ns; INT64_MAX is none, 0 is don't wait).
// Returns the number of events. Only the one blocking poller consumes the
// wake-up sent by rt_poll_break.
int rt_poll_wait(rt_poll_event *ev, int64_t deadline);
// Claims the tasks the events are for and passes each to ready.
int rt_poll_dispatch(const rt_poll_event *ev, int n, void (*ready)(rt_task *, void *), void *ctx);
void rt_poll_break(void);  // ends a blocked rt_poll_wait

// Until fd may be ready for reading (dir 0) or writing (dir 1). seq is what
// rt_io_seq gave before the operation that would have blocked was tried.
// Returns 0, -ETIMEDOUT, -ECANCELED or another -errno. deadline 0 is none.
uint32_t rt_io_seq(int fd, int dir);
int rt_io_wait(int fd, int dir, uint32_t seq, int64_t deadline);
// Wakes the tasks waiting for one direction, for progress that isn't the
// kernel's to report.
void rt_io_wake(int fd, int dir);
// Before fd is closed, or once it is no longer of interest.
void rt_io_forget(int fd);
void rt_io_interrupt(int fd, bool on);
// After fd has come to mean something else: whoever waits for it tries again.
void rt_io_replaced(int fd);
// For descriptors that can't be made non-blocking (stdin, inherited pipes):
// waits until a read would not block. 0 at once for regular files.
int rt_io_read_ready(int fd);
#endif
