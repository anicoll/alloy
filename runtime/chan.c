// Channels, select and the task-blocking mutex.
#include "rt_internal.h"
#include <alloca.h>
#include <stdlib.h>

// A blocked operation, on the blocked task's stack. Queue links are guarded by
// the channel lock; whoever dequeues it must claim the task before using it.
typedef struct waiter {
  struct waiter *next, *prev;
  rt_task *task;
  void *elem;
  int32_t ok;  // 1 done, 0 woken by close
  bool queued;
} waiter;

typedef struct {
  waiter *head, *tail;
} waitq;

typedef struct rt_chan {
  rt_spin lock;
  bool closed;
  bool fired;          // a timer's value has been taken
  int64_t timer_at;    // 0: an ordinary channel
  int64_t period;      // a ticker fires again after this many ns
  uint64_t signals;    // a signal channel: a timer that looks for these
  _Atomic int64_t refs;
  int64_t elem_size, cap, count, head;
  rt_drop_fn drop_elem;
  waitq recvq, sendq;
  _Alignas(16) uint8_t buf[];
} rt_chan;

static inline void enqueue(waitq *q, waiter *w) {
  w->next = NULL;
  w->prev = q->tail;
  if (q->tail) q->tail->next = w;
  else q->head = w;
  q->tail = w;
  w->queued = true;
}
static inline void unlink_waiter(waitq *q, waiter *w) {
  if (w->prev) w->prev->next = w->next;
  else q->head = w->next;
  if (w->next) w->next->prev = w->prev;
  else q->tail = w->prev;
  w->queued = false;
}
// The first waiter still waiting. Ones already woken by a cancel or another
// select case are dropped.
static inline waiter *dequeue(waitq *q) {
  waiter *w;
  while ((w = q->head)) {
    unlink_waiter(q, w);
    if (rt_claim(w->task)) return w;
  }
  return NULL;
}
static inline void wake(waiter *w, int32_t ok) {
  w->ok = ok;
  rt_task *t = w->task;
  rt_set_fired(t, w);
  rt_ready(t);
}

static inline void copy_elem(void *dst, const void *src, int64_t n) {
  if (n == 8) memcpy(dst, src, 8);
  else if (n == 16) memcpy(dst, src, 16);
  else if (n) memcpy(dst, src, (size_t)n);
}
static inline uint8_t *slot(rt_chan *c, int64_t i) {
  int64_t j = c->head + i;
  if (j >= c->cap) j -= c->cap;
  return c->buf + j * c->elem_size;
}

void *rt_chan_new(int64_t elem_size, int64_t cap, rt_drop_fn drop_elem) {
  int64_t bytes;
  if (cap < 0 || __builtin_mul_overflow(cap, elem_size, &bytes) || bytes > (int64_t)1 << 46)
    rt_panic_msg("makechan: size out of range");
  rt_chan *c = rt_alloc((int64_t)sizeof *c + bytes);
  memset(c, 0, sizeof *c);
  atomic_store_explicit(&c->refs, 1, memory_order_relaxed);
  c->elem_size = elem_size;
  c->cap = cap;
  c->drop_elem = drop_elem;
  return c;
}

// The value of a timer is a time.Time: seconds since year 1, nanoseconds, the
// monotonic clock and the location (1 = local).
#define TIMER_WORDS 4
#define UNIX_TO_ABSOLUTE 62135596800LL

void *rt_chan_timer(int64_t ns) {
  rt_chan *c = rt_chan_new(TIMER_WORDS * sizeof(int64_t), 0, NULL);
  c->timer_at = rt_deadline(ns);
  if (!c->timer_at) c->timer_at = 1;
  return c;
}

// The same channel for std's own waits with a limit: nobody is told the time,
// so it is not the clock's service.
void *rt_chan_alarm(int64_t ns) { return rt_chan_timer(ns); }

void *rt_chan_ticker(int64_t ns) {
  if (ns <= 0) rt_panic_msg("non-positive interval for NewTicker");
  rt_chan *c = rt_chan_timer(ns);
  c->period = ns;
  return c;
}

// A stopped ticker never fires again.
void rt_chan_ticker_stop(void *ch) {
  rt_chan *c = ch;
  rt_spin_lock(&c->lock);
  c->fired = true;
  c->period = 0;
  rt_spin_unlock(&c->lock);
}

// A channel of signals is a timer that looks for a pending one.
#define SIGNAL_POLL_NS 20000000
void *rt_chan_signal(uint64_t mask) {
  rt_signal_watch(mask);
  rt_chan *c = rt_chan_new(sizeof(int64_t), 0, NULL);
  c->signals = mask;
  c->timer_at = rt_deadline(SIGNAL_POLL_NS);
  return c;
}

void rt_chan_retain(void *ch) {
  atomic_fetch_add_explicit(&((rt_chan *)ch)->refs, 1, memory_order_relaxed);
}

void rt_chan_release(void *ch) {
  rt_chan *c = ch;
  if (atomic_fetch_sub_explicit(&c->refs, 1, memory_order_acq_rel) != 1) return;
  if (c->drop_elem)
    for (int64_t i = 0; i < c->count; i++) c->drop_elem(slot(c, i));
  rt_free(c, (int64_t)sizeof *c + c->cap * c->elem_size);
}


// The non-blocking halves: called with the channels locked, they unlock on success.
static RT_COLD void send_closed(void) { rt_panic_msg("send on closed channel"); }
static RT_COLD void timer_misuse(void) { rt_panic_msg("send on or close of a timer channel"); }

static inline void unlock_all(rt_chan **chs, int64_t n) {
  for (int64_t i = n - 1; i >= 0; i--) rt_spin_unlock(&chs[i]->lock);
}

static inline bool try_send(rt_chan *c, const void *elem, rt_chan **locked, int64_t nlocked) {
  if (RT_UNLIKELY(c->timer_at)) {
    unlock_all(locked, nlocked);
    timer_misuse();
  }
  if (RT_UNLIKELY(c->closed)) {
    unlock_all(locked, nlocked);
    send_closed();
  }
  waiter *r = dequeue(&c->recvq);
  if (r) {
    copy_elem(r->elem, elem, c->elem_size);
    unlock_all(locked, nlocked);
    wake(r, 1);
    return true;
  }
  if (c->count < c->cap) {
    copy_elem(slot(c, c->count), elem, c->elem_size);
    c->count++;
    unlock_all(locked, nlocked);
    return true;
  }
  return false;
}

// 1 got a value, 0 closed, -1 would block.
static inline int try_recv(rt_chan *c, void *out, rt_chan **locked, int64_t nlocked) {
  waiter *s;
  if (RT_UNLIKELY(c->timer_at)) {
    if (c->fired || rt_timer_clock() < c->timer_at) return -1;
    if (RT_UNLIKELY(c->signals)) {
      int64_t sig = rt_signal_take(c->signals);
      if (!sig) {
        c->timer_at = rt_deadline(SIGNAL_POLL_NS);
        return -1;
      }
      memcpy(out, &sig, sizeof sig);
      unlock_all(locked, nlocked);
      return 1;
    }
    int64_t wall = rt_now_ns();
    int64_t v[TIMER_WORDS] = {wall / 1000000000 + UNIX_TO_ABSOLUTE, wall % 1000000000, rt_mono_ns(), 1};
    memcpy(out, v, sizeof v);
    if (c->period) {
      // Ticks that nobody took are dropped.
      int64_t now = rt_timer_clock();
      c->timer_at += c->period;
      if (c->timer_at <= now) c->timer_at = now + c->period;
    } else {
      c->fired = true;
    }
    unlock_all(locked, nlocked);
    return 1;
  }
  if (c->count > 0) {
    copy_elem(out, slot(c, 0), c->elem_size);
    if (++c->head == c->cap) c->head = 0;
    c->count--;
    s = dequeue(&c->sendq);
    if (s) {
      copy_elem(slot(c, c->count), s->elem, c->elem_size);
      c->count++;
    }
    unlock_all(locked, nlocked);
    if (s) wake(s, 1);
    return 1;
  }
  s = dequeue(&c->sendq);
  if (s) {
    copy_elem(out, s->elem, c->elem_size);
    unlock_all(locked, nlocked);
    wake(s, 1);
    return 1;
  }
  if (c->closed) {
    unlock_all(locked, nlocked);
    return 0;
  }
  return -1;
}

// Queues w and parks. Called with c locked; returns unlocked. False if
// cancelled, in which case nothing was transferred.
static RT_NOINLINE bool block(rt_chan *c, waitq *q, waiter *w) {
  rt_task *t = rt_current();
  w->task = t;
  enqueue(q, w);
  if (!rt_prepare_cancellable(t)) {
    unlink_waiter(q, w);
    rt_spin_unlock(&c->lock);
    return false;
  }
  rt_spin_unlock(&c->lock);
  rt_park(t);
  bool cancelled = atomic_load(rt_wake_word(t)) == RT_CANCELLED;
  if (cancelled) {
    rt_spin_lock(&c->lock);
    if (w->queued) unlink_waiter(q, w);
    rt_spin_unlock(&c->lock);
  }
  atomic_store_explicit(rt_wake_word(t), RT_RUNNING, memory_order_relaxed);
  return !cancelled;
}

bool rt_chan_send(void *ch, const void *elem) {
  rt_chan *c = ch;
  rt_sched_point();
  rt_spin_lock(&c->lock);
  if (try_send(c, elem, &c, 1)) return true;
  waiter w = {.elem = (void *)elem};
  if (!block(c, &c->sendq, &w)) return false;
  if (RT_UNLIKELY(!w.ok)) send_closed();
  return true;
}

bool rt_chan_recv(void *ch, void *out) {
  rt_chan *c = ch;
  rt_sched_point();
  rt_spin_lock(&c->lock);
  int r = try_recv(c, out, &c, 1);
  if (r >= 0) return r;
  while (RT_UNLIKELY(c->timer_at && !c->fired)) {
    rt_spin_unlock(&c->lock);
    if (!rt_sleep_until(c->timer_at)) return false;
    rt_spin_lock(&c->lock);
    if ((r = try_recv(c, out, &c, 1)) >= 0) return r;
  }
  waiter w = {.elem = out};
  if (!block(c, &c->recvq, &w)) return false;
  return w.ok;
}

void rt_chan_close(void *ch) {
  rt_chan *c = ch;
  rt_sched_point();
  rt_spin_lock(&c->lock);
  if (c->closed) {
    rt_spin_unlock(&c->lock);
    rt_panic_msg("close of closed channel");
  }
  if (c->timer_at) {
    rt_spin_unlock(&c->lock);
    timer_misuse();
  }
  c->closed = true;
  waiter *woken = NULL, *w;
  while ((w = dequeue(&c->recvq))) w->next = woken, woken = w;
  while ((w = dequeue(&c->sendq))) w->next = woken, woken = w;
  rt_spin_unlock(&c->lock);
  while (woken) {
    w = woken;
    woken = w->next;  // w is gone once its task runs
    wake(w, 0);
  }
}

int64_t rt_chan_len(void *ch) {
  rt_chan *c = ch;
  rt_spin_lock(&c->lock);
  int64_t n = c->count;
  rt_spin_unlock(&c->lock);
  return n;
}

// Locks the channels of all cases once each, in address order. Returns how many.
static int64_t lock_cases(rt_select_case *cases, int64_t n, rt_chan **locked) {
  int64_t m = 0;
  for (int64_t i = 0; i < n; i++) {
    rt_chan *c = cases[i].ch;
    int64_t j = m;
    while (j > 0 && (uintptr_t)locked[j - 1] > (uintptr_t)c) j--;
    if (j > 0 && locked[j - 1] == c) continue;
    memmove(locked + j + 1, locked + j, (size_t)(m - j) * sizeof *locked);
    locked[j] = c;
    m++;
  }
  for (int64_t i = 0; i < m; i++) rt_spin_lock(&locked[i]->lock);
  return m;
}

int64_t rt_select(rt_select_case *cases, int64_t n, bool has_default) {
  rt_sched_point();
  rt_chan **locked = alloca((size_t)n * sizeof *locked);
  uint32_t *order = alloca((size_t)n * sizeof *order);
  for (int64_t i = 0; i < n; i++) {  // inside-out shuffle
    int64_t j = (int64_t)(((uint64_t)rt_rand() * (uint64_t)(i + 1)) >> 32);
    order[i] = order[j];
    order[j] = (uint32_t)i;
  }
  int64_t m = lock_cases(cases, n, locked);
  rt_task *t = NULL;
  waiter *ws = NULL;
retry:;
  int64_t due = INT64_MAX;  // the earliest timer case
  for (int64_t k = 0; k < n; k++) {
    rt_select_case *sc = &cases[order[k]];
    if (sc->is_send) {
      if (try_send(sc->ch, sc->elem, locked, m)) {
        sc->ok = 1;
        return order[k];
      }
    } else {
      rt_chan *c = sc->ch;
      int r = try_recv(c, sc->elem, locked, m);
      if (r >= 0) {
        sc->ok = r;
        return order[k];
      }
      if (RT_UNLIKELY(c->timer_at && !c->fired && c->timer_at < due)) due = c->timer_at;
    }
  }
  if (has_default) {
    unlock_all(locked, m);
    return -1;
  }
  if (!t) {
    t = rt_current();
    ws = alloca((size_t)n * sizeof *ws);
  }
  for (int64_t i = 0; i < n; i++) {
    rt_chan *c = cases[i].ch;
    ws[i] = (waiter){.task = t, .elem = cases[i].elem};
    enqueue(cases[i].is_send ? &c->sendq : &c->recvq, &ws[i]);
  }
  rt_set_fired(t, NULL);
  bool park = rt_prepare_cancellable(t);
  if (park) {
    // The lock list is read again after waking; nothing else changes it.
    unlock_all(locked, m);
    if (RT_UNLIKELY(due != INT64_MAX)) {
      rt_timer_arm(t, due);
      rt_park(t);
      rt_timer_disarm(t);
    } else {
      rt_park(t);
    }
    for (int64_t i = 0; i < m; i++) rt_spin_lock(&locked[i]->lock);
  }
  for (int64_t i = 0; i < n; i++) {
    rt_chan *c = cases[i].ch;
    if (ws[i].queued) unlink_waiter(cases[i].is_send ? &c->sendq : &c->recvq, &ws[i]);
  }
  bool cancelled = !park || atomic_load(rt_wake_word(t)) == RT_CANCELLED;
  atomic_store_explicit(rt_wake_word(t), RT_RUNNING, memory_order_relaxed);
  waiter *w = cancelled ? NULL : rt_get_fired(t);
  if (!cancelled && !w) goto retry;  // a timer came due
  unlock_all(locked, m);
  if (cancelled) return -1;
  int64_t i = w - ws;
  if (cases[i].is_send && !w->ok) send_closed();
  cases[i].ok = w->ok;
  return i;
}

// ---- busy word of a closure ----
// It stays set when a guarded call ends in a panic inside: what the closure
// captured is in no known state, so it can't be called again, nor dropped.

bool rt_closure_idle(void *busy) {
  return atomic_load_explicit((_Atomic uint64_t *)busy, memory_order_acquire) == 0;
}

__attribute__((always_inline)) inline void rt_closure_enter(void *busy) {
  _Atomic uint64_t *w = busy;
  uint64_t was;
  if (RT_LIKELY(!rt_mt)) {
    was = atomic_load_explicit(w, memory_order_relaxed);
    atomic_store_explicit(w, 1, memory_order_relaxed);
  } else {
    was = atomic_exchange_explicit(w, 1, memory_order_acquire);
  }
  if (RT_UNLIKELY(was))
    rt_panic_msg("a func that changes what it captured was called while it was already running");
}

__attribute__((always_inline)) inline void rt_closure_leave(void *busy) {
  atomic_store_explicit((_Atomic uint64_t *)busy, 0, memory_order_release);
}

// ---- mutex ----
// The word: bit 0 held, bit 1 someone is queued. Waiters live in a table keyed
// by the word's address. Unlock wakes the first, which competes again.
// Bit 2: a panic ended the call that held it, and what it guards is in no known
// state. That is for good; the held bit stays set too.

#define LOCKED 1u
#define QUEUED 2u
#define POISONED 4u
#define NBUCKET 251

typedef struct mwaiter {
  struct mwaiter *next;
  void *key;
  rt_task *task;
} mwaiter;

static struct {
  _Alignas(64) rt_spin lock;
  mwaiter *head, *tail;
} buckets[NBUCKET];

static inline unsigned bucket_of(void *m) { return (unsigned)(((uintptr_t)m >> 3) % NBUCKET); }

static RT_COLD _Noreturn void poisoned(void) {
  rt_panic_msg("lock of a mutex that a panic left locked");
}

static RT_NOINLINE void lock_slow(_Atomic uint64_t *w) {
  bool woken = false;
  for (;;) {
    for (int i = 0; i < 40; i++) {
      uint64_t v = atomic_load_explicit(w, memory_order_relaxed);
      if (RT_UNLIKELY(v & POISONED)) poisoned();
      if (!(v & LOCKED) &&
          atomic_compare_exchange_weak_explicit(w, &v, v | LOCKED, memory_order_acquire,
                                                memory_order_relaxed))
        return;
      for (int k = 0; k < 4; k++) rt_relax();
    }
    unsigned b = bucket_of(w);
    rt_spin_lock(&buckets[b].lock);
    // Unlock takes the bucket lock before clearing a queued word, so once
    // QUEUED is set on a held word the wake can't be missed.
    uint64_t v = atomic_load(w);
    bool queued = false;
    while ((v & (LOCKED | POISONED)) == LOCKED) {
      if (atomic_compare_exchange_weak(w, &v, v | QUEUED)) {
        queued = true;
        break;
      }
    }
    if (!queued) {
      rt_spin_unlock(&buckets[b].lock);
      continue;
    }
    mwaiter me = {.key = w, .task = rt_current()};
    if (woken) {  // keep our place
      me.next = buckets[b].head;
      buckets[b].head = &me;
      if (!buckets[b].tail) buckets[b].tail = &me;
    } else {
      if (buckets[b].tail) buckets[b].tail->next = &me;
      else buckets[b].head = &me;
      buckets[b].tail = &me;
    }
    rt_spin_unlock(&buckets[b].lock);
    rt_park(me.task);
    woken = true;
  }
}

static RT_NOINLINE void unlock_slow(_Atomic uint64_t *w) {
  unsigned b = bucket_of(w);
  rt_spin_lock(&buckets[b].lock);
  mwaiter **p = &buckets[b].head, *prev = NULL, *found = NULL;
  while (*p && (*p)->key != (void *)w) prev = *p, p = &(*p)->next;
  bool more = false;
  if (*p) {
    found = *p;
    *p = found->next;
    if (buckets[b].tail == found) buckets[b].tail = prev;
    for (mwaiter *q = *p; q; q = q->next)
      if (q->key == (void *)w) {
        more = true;
        break;
      }
  }
  atomic_store_explicit(w, more ? QUEUED : 0, memory_order_release);
  rt_spin_unlock(&buckets[b].lock);
  if (found) rt_ready(found->task);
}

__attribute__((always_inline)) inline void rt_mutex_lock(void *m) {
  _Atomic uint64_t *w = m;
  if (RT_LIKELY(!rt_mt)) {
    // One thread: tasks only switch when they block, so no race here.
    if (RT_LIKELY(atomic_load_explicit(w, memory_order_relaxed) == 0)) {
      atomic_store_explicit(w, LOCKED, memory_order_relaxed);
      return;
    }
  } else {
    rt_sched_point();
    uint64_t e = 0;
    if (RT_LIKELY(atomic_compare_exchange_strong_explicit(w, &e, LOCKED, memory_order_acquire,
                                                          memory_order_relaxed)))
      return;
  }
  lock_slow(w);
}

__attribute__((always_inline)) inline void rt_mutex_release(void *m) {
  _Atomic uint64_t *w = m;
  uint64_t e = LOCKED;
  if (RT_UNLIKELY(!atomic_compare_exchange_strong_explicit(w, &e, 0, memory_order_release,
                                                           memory_order_relaxed)))
    unlock_slow(w);
}

__attribute__((always_inline)) inline void rt_mutex_unlock(void *m) {
  rt_mutex_release(m);
  rt_sched_point();
}

// Every waiter finds out for itself.
static void mutex_poison(_Atomic uint64_t *w) {
  unsigned b = bucket_of(w);
  mwaiter *woken = NULL, *last = NULL;
  rt_spin_lock(&buckets[b].lock);
  atomic_store(w, LOCKED | POISONED);
  for (mwaiter **p = &buckets[b].head; *p;) {
    mwaiter *q = *p;
    if (q->key == (void *)w) {
      *p = q->next;
      q->next = woken;
      woken = q;
    } else {
      last = q;
      p = &q->next;
    }
  }
  buckets[b].tail = last;
  rt_spin_unlock(&buckets[b].lock);
  while (woken) {
    rt_task *t = woken->task;
    woken = woken->next;  // gone once its task runs
    rt_ready(t);
  }
}

// ---- readers-writer lock ----
// Four words, zero is unlocked. Waiters are served in arrival order, so writers
// aren't starved; unlock hands the lock over before waking.

typedef struct rwaiter {
  struct rwaiter *next;
  rt_task *task;
  bool write, poisoned;
} rwaiter;

typedef struct {
  rt_spin lock;
  int32_t readers;  // -1: a writer
  rwaiter *head, *tail;
  int64_t poisoned;  // as for the mutex
} rt_rwlock;
_Static_assert(sizeof(rt_rwlock) <= 32, "RWMutex keeps 4 words");

void rt_rw_lock(void *m, bool write) {
  rt_rwlock *l = m;
  rt_sched_point();
  rt_spin_lock(&l->lock);
  if (RT_UNLIKELY(l->poisoned)) {
    rt_spin_unlock(&l->lock);
    poisoned();
  }
  if (!l->head && (write ? l->readers == 0 : l->readers >= 0)) {
    l->readers = write ? -1 : l->readers + 1;
    rt_spin_unlock(&l->lock);
    return;
  }
  rwaiter me = {.task = rt_current(), .write = write};
  if (l->head) l->tail->next = &me;
  else l->head = &me;
  l->tail = &me;
  rt_spin_unlock(&l->lock);
  rt_park(me.task);
  if (RT_UNLIKELY(me.poisoned)) poisoned();
}

void rt_rw_unlock(void *m, bool write) {
  rt_rwlock *l = m;
  rt_spin_lock(&l->lock);
  l->readers = write ? 0 : l->readers - 1;
  rwaiter *first = l->head, *last = NULL;
  while (l->head && (l->head->write ? l->readers == 0 : l->readers >= 0)) {
    last = l->head;
    l->readers = last->write ? -1 : l->readers + 1;
    l->head = last->next;
  }
  if (last) last->next = NULL;
  rt_spin_unlock(&l->lock);
  if (!last) first = NULL;
  while (first) {
    rt_task *t = first->task;
    first = first->next;  // gone once its task runs
    rt_ready(t);
  }
  rt_sched_point();
}

static void rw_poison(rt_rwlock *l) {
  rt_spin_lock(&l->lock);
  l->poisoned = 1;
  rwaiter *first = l->head;
  l->head = NULL;
  rt_spin_unlock(&l->lock);
  while (first) {
    rt_task *t = first->task;
    first->poisoned = true;
    first = first->next;  // gone once its task runs
    rt_ready(t);
  }
}

bool rt_rw_poisoned(void *m) { return ((rt_rwlock *)m)->poisoned != 0; }

// ---- locks that are held ----
// The with methods list the locks they take, once the program has made a
// guarded call. A generator that yields inside with keeps the lock on its list,
// and a panic of the call it was made in leaves it locked.

__attribute__((always_inline)) inline void rt_held_enter(void *node, void *lock, int64_t kind) {
  rt_held *n = node;
  n->prev = NULL;
  if (RT_UNLIKELY(RT_GUARDS())) rt_held_add(n, lock, kind);
}

__attribute__((always_inline)) inline void rt_held_leave(void *node) {
  rt_held *n = node;
  if (RT_UNLIKELY(n->prev != NULL)) {
    *n->prev = n->next;
    if (n->next) n->next->prev = n->prev;
  }
}

// The task that held it has panicked.
void rt_held_drop(rt_held *n) {
  bool permit;
  switch (n->kind) {
  case HELD_MUTEX: mutex_poison(n->lock); break;
  case HELD_WRITE: rw_poison(n->lock); break;
  case HELD_READ: rt_rw_unlock(n->lock, false); break;
  case HELD_PERMIT: rt_chan_recv(n->lock, &permit); break;
  }
}
