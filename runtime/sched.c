// Stackful coroutines on an M:N work-stealing scheduler (after Go's).
//
// Each worker thread owns a deque of runnable tasks plus a "next" slot for the
// task it readied last, which runs first and keeps spawn+wait and channel
// ping-pong on one core. The owner takes tasks that have never run newest
// first, so a tree of tasks is walked depth first and needs few stacks; tasks
// that have run are taken oldest first, as are stolen ones. A global list takes
// overflow. Idle workers spin
// briefly, then sleep on a futex; the earliest timer bounds the sleep.
//
// A monitor thread adds a spare worker when the others can't get to something:
// a timer is late because they are all computing, or queued tasks wait while
// one sits in a blocking system call. Spares retire when no longer needed. It
// also gives back the memory of stacks a burst left behind.
//
// ALLOY_SCHED_SEED=n replaces all of it with one thread that picks the next
// task at random from a seeded generator, so that a run can be repeated.
//
// A task may be readied before it has finished switching out. on_cpu covers
// that: whoever resumes it first waits for the old switch to complete.
#include "netpoll.h"
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <signal.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>

#if defined(__SANITIZE_THREAD__)
#define RT_TSAN 1
#elif defined(__has_feature)
#if __has_feature(thread_sanitizer)
#define RT_TSAN 1
#endif
#endif
#ifdef RT_TSAN  // declared here: the header is not always installed
void *__tsan_get_current_fiber(void);
void *__tsan_create_fiber(unsigned flags);
void __tsan_destroy_fiber(void *fiber);
void __tsan_switch_to_fiber(void *fiber, unsigned flags);
#endif

#ifdef RT_ASAN
void __sanitizer_start_switch_fiber(void **fake_stack_save, const void *bottom, size_t size);
void __sanitizer_finish_switch_fiber(void *fake_stack_save, const void **bottom_old, size_t *size_old);
void __asan_unpoison_memory_region(void const volatile *addr, size_t size);
#endif

#ifndef MADV_GUARD_INSTALL
#define MADV_GUARD_INSTALL 102
#endif

#ifdef RT_ASAN
#define STACK_SIZE (2 * 1024 * 1024)  // redzones and unoptimised frames
#else
#define STACK_SIZE (256 * 1024)
#endif
#define ROOT_STACK_SIZE (256 * 1024 * 1024)
#define GUARD_SIZE (64 * 1024)  // wide, so a large frame can't step over it
#define RING 256
#define LOCAL_STACKS 32
#define GLOBAL_STACKS 16384  // kept mapped: munmap costs every thread a TLB flush
#define WARM_STACKS 64       // never trimmed
#define TRIM_NS 200000000
#define MONITOR_NS 10000000
#define LATE_NS 1000000      // how late a timer is before a spare is called
#define MAX_SPARES 4         // beyond those replacing blocked workers
#define STACK_BATCH 16
#define SPIN_NS 20000
#define STEAL_NEXT_NS 3000
#define NEVER INT64_MAX

enum { T_RUNNING, T_PARKED, T_YIELDED, T_DONE };
#define WAITER_DONE ((rt_task *)1)

// Starting and finishing a task costs one atomic each. A task or scope is only
// put where a cancel can find it once something inside has to block.
#define OWNER_WAITS 0x80000000u
#define CANCELLED 1u
#define DIED 2u
typedef struct rt_scope {
  rt_spin lock;  // guards tasks and children
  _Atomic uint32_t cancelled;   // CANCELLED, and DIED once a task of it has panicked
  _Atomic uint32_t pending;     // unfinished tasks, plus OWNER_WAITS
  _Atomic uint32_t registered;  // 2: linked into parent's children
  struct rt_scope *parent;
  rt_task *owner;  // parked in join
  rt_task *tasks;  // unfinished tasks that have blocked
  struct rt_scope *children, *sib_next, *sib_prev;
} rt_scope;
_Static_assert(sizeof(rt_scope) == 64, "a scope is 8 words");

struct rt_task {
  void *sp;
  uint8_t *stack;  // top; NULL until first run
  uint8_t *guard;  // low end of the guard under the stack in use
  _Atomic uint32_t wake;
  _Atomic uint32_t on_cpu;
  _Atomic uint32_t refs;
  uint8_t state;
  _Atomic uint8_t waited;
  uint8_t taken;
  uint8_t linked;  // in scope->tasks
  uint8_t died;    // by a panic: there is no result
  _Atomic uint8_t handoff;  // counts "task done" and "handle gone"; see below
  rt_task *qnext;
  rt_scope *scope;      // the one it belongs to
  rt_scope *cur_scope;  // innermost open
  rt_task *snext, *sprev;
  _Atomic(rt_task *) waiter;
  void *fired;  // the select waiter that won
  struct rt_coro *co;      // the innermost coroutine it is running
  struct rt_coro *region;  // the guarded call it is part of, or NULL
  rt_held *held;           // locks taken outside coroutines
  int64_t deadline, timer_idx;
  rt_entry_fn entry;
  rt_drop_fn drop_result;
  int64_t size, result_off;
#ifdef RT_TSAN
  void *fiber;
#endif
#ifdef RT_ASAN
  void *fake_stack;
  bool started;
#endif
};
#define HDR (((int64_t)sizeof(rt_task) + 15) & ~(int64_t)15)

typedef struct rt_worker {
  _Atomic(rt_task *) next;
  rt_spin qlock;  // guards head, tail, ring; uncontended unless stolen from
  _Atomic uint32_t head, tail;  // atomic so that others may peek
  rt_task *ring[RING];
  _Atomic uint64_t tick;
  rt_task *cur;
  void *sched_sp;
  uint32_t rng, next_run;
  uint8_t *stacks;  // free list
  int nstacks;
  bool spinning, on_idle;
  _Atomic uint32_t blocking;  // odd while in a system call that may block
  uint32_t seen_blocking;     // the monitor's last look
  struct rt_worker *idle_next;
  _Atomic uint32_t park;
  uint8_t *guard_lo;  // of the running task
  pthread_t thread;
#ifdef RT_TSAN
  void *fiber;
#endif
#ifdef RT_ASAN
  void *fake_stack;
  const void *stack_lo;  // of the thread itself, learned at the first switch
  size_t stack_len;
#endif
} __attribute__((aligned(64))) rt_worker;

RT_TLS RT_HIDDEN rt_worker *rt_tls_worker;
RT_TLS_ACCESSOR(rt_worker *, rt_tls_worker)
bool rt_mt;
bool rt_seeded_on;

#define MAX_WORKERS 256
static rt_worker workers[MAX_WORKERS];
static int ntarget = 1;               // workers wanted
static _Atomic int nworkers = 1;      // that have a thread; only grows
static _Atomic int nactive = 1;       // not retired; changed under idle.lock
#define rt_seeded rt_seeded_on        // ALLOY_SCHED_SEED
static struct {
  _Atomic uint32_t word;
  _Atomic bool asleep;  // until a worker leaves the idle list
  bool running;
} mon;

static struct {
  rt_spin lock;
  rt_task *head, *tail;
  rt_task *starved, *starved_tail;  // waiting for a stack
  _Atomic int64_t count, nstarved;
  uint8_t *stacks, *cold;  // cold ones have had their memory released
  int nstacks, ncold;
  int low;  // fewest in stacks since the last trim
} gq;

// Stacks past the cap, for the monitor to unmap in batches. Separate from
// gq so the global queue keeps its layout; its lock is only taken on the
// global path, after gq's pools are empty.
static struct {
  rt_spin lock;
  uint8_t *head;
  _Atomic int n;  // read lock-free by unmap_surplus
} surplus_pool;

static struct {
  rt_spin lock;
  rt_worker *head, *retired;
  _Atomic int count, spinning;
} idle;

static struct {
  rt_spin lock;
  rt_task **heap;
  int64_t len, cap;
  _Atomic int64_t next;  // earliest deadline
} timers = {.next = NEVER};

static _Atomic(rt_worker *) poller;  // the idle worker sleeping in rt_poll_wait
static _Atomic int64_t polled_at;    // the last look at the descriptors

static _Atomic int64_t live_stacks;
static int64_t max_stacks = INT64_MAX;
static bool can_spin;  // pointless on one CPU
static bool guard_advice = true;  // MADV_GUARD_INSTALL: no extra mappings

static inline rt_worker *self_w(void) {
  rt_worker **p;
  RT_TLS_ADDR(rt_tls_worker, p);
  return *p;
}

rt_task *rt_current(void) { return self_w()->cur; }
_Atomic uint32_t *rt_wake_word(rt_task *t) { return &t->wake; }
void rt_set_fired(rt_task *t, void *w) { t->fired = w; }
void *rt_get_fired(rt_task *t) { return t->fired; }

uint32_t rt_rand(void) {
  rt_worker *w = self_w();
  uint32_t x = w->rng;
  x ^= x << 13;
  x ^= x >> 17;
  x ^= x << 5;
  return w->rng = x;
}

// ---- context switch: callee-saved registers only (macOS: ctx_darwin.S) ----

RT_HIDDEN void rt_ctx_switch(void **save_sp, void *new_sp);
// Calls fn on a stack that rt_ctx_switch has left, from where it left it. Linux only.
RT_HIDDEN void rt_ctx_call(void *sp, void (*fn)(void));
RT_HIDDEN void rt_task_trampoline(void);

#if defined(__x86_64__)
#ifndef __APPLE__
__asm__(
    ".pushsection .text\n"
    ".p2align 4\n"
    ".globl rt_ctx_switch\n.hidden rt_ctx_switch\n.type rt_ctx_switch,@function\n"
    "rt_ctx_switch:\n"
    "  pushq %rbp\n  pushq %rbx\n  pushq %r12\n  pushq %r13\n  pushq %r14\n  pushq %r15\n"
    "  movq %rsp, (%rdi)\n"
    "  movq %rsi, %rsp\n"
    "  popq %r15\n  popq %r14\n  popq %r13\n  popq %r12\n  popq %rbx\n  popq %rbp\n"
    "  popq %rcx\n  jmpq *%rcx\n"
    ".size rt_ctx_switch,.-rt_ctx_switch\n"
    ".p2align 4\n"
    ".globl rt_ctx_call\n.hidden rt_ctx_call\n.type rt_ctx_call,@function\n"
    "rt_ctx_call:\n"
    "  movq %rdi, %rsp\n"
    "  popq %r15\n  popq %r14\n  popq %r13\n  popq %r12\n  popq %rbx\n  popq %rbp\n"
    "  jmpq *%rsi\n"
    ".size rt_ctx_call,.-rt_ctx_call\n"
    ".p2align 4\n"
    ".globl rt_task_trampoline\n.hidden rt_task_trampoline\n.type rt_task_trampoline,@function\n"
    "rt_task_trampoline:\n"
    "  .cfi_startproc\n  .cfi_undefined rip\n"
    "  movq %r12, %rdi\n"
    "  andq $-16, %rsp\n"
    "  callq *%r13\n"
    "  ud2\n"
    "  .cfi_endproc\n"
    ".size rt_task_trampoline,.-rt_task_trampoline\n"
    ".popsection\n");
#endif

// A stack that calls fn(arg) when first switched to. fn must not return.
static void *ctx_make(uint8_t *top, void (*fn)(void *), void *arg) {
  uint64_t *sp = (uint64_t *)(top - 16) - 7;
  memset(sp, 0, 7 * 8);
  sp[2] = (uint64_t)fn;   // r13
  sp[3] = (uint64_t)arg;  // r12
  sp[6] = (uint64_t)&rt_task_trampoline;
  return sp;
}
#else
#ifndef __APPLE__
__asm__(
    ".pushsection .text\n"
    ".p2align 4\n"
    ".globl rt_ctx_switch\n.hidden rt_ctx_switch\n.type rt_ctx_switch,%function\n"
    "rt_ctx_switch:\n"
    "  sub sp, sp, #160\n"
    "  stp x19, x20, [sp, #0]\n  stp x21, x22, [sp, #16]\n  stp x23, x24, [sp, #32]\n"
    "  stp x25, x26, [sp, #48]\n  stp x27, x28, [sp, #64]\n  stp x29, x30, [sp, #80]\n"
    "  stp d8, d9, [sp, #96]\n  stp d10, d11, [sp, #112]\n"
    "  stp d12, d13, [sp, #128]\n  stp d14, d15, [sp, #144]\n"
    "  mov x9, sp\n  str x9, [x0]\n  mov sp, x1\n"
    "  ldp x19, x20, [sp, #0]\n  ldp x21, x22, [sp, #16]\n  ldp x23, x24, [sp, #32]\n"
    "  ldp x25, x26, [sp, #48]\n  ldp x27, x28, [sp, #64]\n  ldp x29, x30, [sp, #80]\n"
    "  ldp d8, d9, [sp, #96]\n  ldp d10, d11, [sp, #112]\n"
    "  ldp d12, d13, [sp, #128]\n  ldp d14, d15, [sp, #144]\n"
    "  add sp, sp, #160\n  ret\n"
    ".size rt_ctx_switch,.-rt_ctx_switch\n"
    ".p2align 4\n"
    ".globl rt_ctx_call\n.hidden rt_ctx_call\n.type rt_ctx_call,%function\n"
    "rt_ctx_call:\n"
    "  mov x9, x1\n  mov sp, x0\n"
    "  ldp x19, x20, [sp, #0]\n  ldp x21, x22, [sp, #16]\n  ldp x23, x24, [sp, #32]\n"
    "  ldp x25, x26, [sp, #48]\n  ldp x27, x28, [sp, #64]\n  ldp x29, x30, [sp, #80]\n"
    "  add sp, sp, #160\n  br x9\n"
    ".size rt_ctx_call,.-rt_ctx_call\n"
    ".p2align 4\n"
    ".globl rt_task_trampoline\n.hidden rt_task_trampoline\n.type rt_task_trampoline,%function\n"
    "rt_task_trampoline:\n"
    "  .cfi_startproc\n  .cfi_undefined x30\n"
    "  mov x0, x19\n"
    "  blr x20\n"
    "  brk #1\n"
    "  .cfi_endproc\n"
    ".size rt_task_trampoline,.-rt_task_trampoline\n"
    ".popsection\n");
#endif

static void *ctx_make(uint8_t *top, void (*fn)(void *), void *arg) {
  uint64_t *sp = (uint64_t *)(top - 16) - 20;
  memset(sp, 0, 20 * 8);
  sp[0] = (uint64_t)arg;  // x19
  sp[1] = (uint64_t)fn;   // x20
  sp[11] = (uint64_t)&rt_task_trampoline;  // x30
  return sp;
}
#endif

static void task_main(void *arg);
static void ctx_init(rt_task *t) {
  t->sp = ctx_make(t->stack, task_main, t);
  t->guard = t->stack - (t->scope ? STACK_SIZE : ROOT_STACK_SIZE) - GUARD_SIZE;
}

static inline void switch_out(rt_task *t) {
  rt_worker *w = self_w();
#ifdef RT_TSAN
  __tsan_switch_to_fiber(w->fiber, 0);
#endif
#ifdef RT_ASAN
  // A finished task gives up its fake stack.
  __sanitizer_start_switch_fiber(t->state == T_DONE ? NULL : &t->fake_stack, w->stack_lo, w->stack_len);
#endif
  rt_ctx_switch(&t->sp, w->sched_sp);
#ifdef RT_ASAN
  w = self_w();  // may be another thread now
  __sanitizer_finish_switch_fiber(t->fake_stack, &w->stack_lo, &w->stack_len);
#endif
}

// A result nobody took is dropped by whichever comes second: the task finishing
// or its handle going. Either way that is on a task's stack, so a drop method
// may block, which the scheduler can't.
static inline void drop_if_second(rt_task *t) {
  if (t->drop_result && !t->taken &&
      atomic_fetch_add_explicit(&t->handoff, 1, memory_order_acq_rel) == 1)
    t->drop_result((char *)t + t->result_off);
}

static void task_main(void *arg) {
  rt_task *t = arg;
#ifdef RT_ASAN
  rt_worker *w = self_w();
  __sanitizer_finish_switch_fiber(NULL, &w->stack_lo, &w->stack_len);
#endif
  t->entry((char *)t + HDR, (char *)t + t->result_off);
  drop_if_second(t);
  t->state = T_DONE;
  switch_out(t);
  __builtin_trap();
}

// ---- stacks ----

static uint8_t *stack_map(size_t size) {
  uint8_t *m = mmap(NULL, size + GUARD_SIZE, PROT_READ | PROT_WRITE,
                    MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
  if (m == MAP_FAILED) return NULL;
  if (size == STACK_SIZE) os_no_hugepage(m, size + GUARD_SIZE);
  if (!guard_advice || madvise(m, GUARD_SIZE, MADV_GUARD_INSTALL) != 0) {
    if (mprotect(m, GUARD_SIZE, PROT_NONE) != 0) {
      munmap(m, size + GUARD_SIZE);
      return NULL;
    }
  }
  return m + GUARD_SIZE + size;
}
#define STACK_LINK(top) (*(uint8_t **)((top) - 8))

// A new task stack. mmap serialises every thread of the process, so when many
// are wanted they are mapped STACK_BATCH at a time and the rest cached. (Only
// with guard advice: mprotect would cost as much as mapping them one by one.)
static uint8_t *stack_new(rt_worker *w) {
  const size_t one = STACK_SIZE + GUARD_SIZE;
  if (guard_advice && atomic_load(&live_stacks) >= STACK_BATCH &&
      atomic_load(&live_stacks) + STACK_BATCH <= max_stacks) {
    uint8_t *m = mmap(NULL, STACK_BATCH * one, PROT_READ | PROT_WRITE,
                      MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    if (m != MAP_FAILED) {
      os_no_hugepage(m, STACK_BATCH * one);
      int n = 0;
      while (n < STACK_BATCH && madvise(m + n * one, GUARD_SIZE, MADV_GUARD_INSTALL) == 0) n++;
      if (n < STACK_BATCH) munmap(m + n * one, (STACK_BATCH - n) * one);
      if (n) {
        atomic_fetch_add(&live_stacks, n);
        for (int i = 1; i < n; i++) {
          uint8_t *top = m + i * one + one;
          STACK_LINK(top) = w->stacks;
          w->stacks = top;
          w->nstacks++;
        }
        return m + one;
      }
    }
  }
  uint8_t *s;
  if (atomic_fetch_add(&live_stacks, 1) < max_stacks && (s = stack_map(STACK_SIZE))) return s;
  atomic_fetch_sub(&live_stacks, 1);
  return NULL;
}

static uint8_t *stack_get(rt_worker *w) {
  uint8_t *s = w->stacks;
  if (s) {
    w->stacks = STACK_LINK(s);
    w->nstacks--;
    return s;
  }
  rt_spin_lock(&gq.lock);
  s = gq.stacks;
  if (s) {
    gq.stacks = STACK_LINK(s);
    if (--gq.nstacks < gq.low) gq.low = gq.nstacks;
  } else if ((s = gq.cold)) {
    gq.cold = STACK_LINK(s);
    gq.ncold--;
  } else {
    rt_spin_unlock(&gq.lock);
    rt_spin_lock(&surplus_pool.lock);
    s = surplus_pool.head;
    if (s) {
      surplus_pool.head = STACK_LINK(s);
      atomic_fetch_sub(&surplus_pool.n, 1);
    }
    rt_spin_unlock(&surplus_pool.lock);
    if (s) return s;
    return stack_new(w);
  }
  rt_spin_unlock(&gq.lock);
  if (s) return s;
  return stack_new(w);
}

static void global_push_locked(rt_task *t) {
  t->qnext = NULL;
  if (gq.tail) gq.tail->qnext = t;
  else gq.head = t;
  gq.tail = t;
  atomic_fetch_add(&gq.count, 1);
}

static void wake_one(void);
static inline void wake_if_needed(void) {
  if (RT_UNLIKELY(atomic_load(&idle.count) > 0) && atomic_load(&idle.spinning) == 0) wake_one();
}

static void stack_put(rt_worker *w, uint8_t *s) {
  if (RT_UNLIKELY(atomic_load(&gq.nstarved) > 0)) {
    // Give it straight to a task that could not get one.
    rt_spin_lock(&gq.lock);
    rt_task *t = gq.starved;
    if (t) {
      gq.starved = t->qnext;
      if (!gq.starved) gq.starved_tail = NULL;
      atomic_fetch_sub(&gq.nstarved, 1);
      t->stack = s;
      ctx_init(t);
      global_push_locked(t);
    }
    rt_spin_unlock(&gq.lock);
    if (t) {
      wake_if_needed();
      return;
    }
  }
  if (w->nstacks < LOCAL_STACKS) {
    STACK_LINK(s) = w->stacks;
    w->stacks = s;
    w->nstacks++;
    return;
  }
  rt_spin_lock(&gq.lock);
  bool keep = gq.nstacks + gq.ncold < GLOBAL_STACKS;
  if (keep) {
    STACK_LINK(s) = gq.stacks;
    gq.stacks = s;
    gq.nstacks++;
  }
  rt_spin_unlock(&gq.lock);
  if (keep) return;
  // One munmap per stack takes the process-wide memory lock and interrupts
  // every CPU; at 100k tasks that dominates finishing them. Park it instead
  // and let the monitor unmap neighbours together.
  rt_spin_lock(&surplus_pool.lock);
  STACK_LINK(s) = surplus_pool.head;
  surplus_pool.head = s;
  atomic_fetch_add(&surplus_pool.n, 1);
  rt_spin_unlock(&surplus_pool.lock);
}

// Releases the pages of pooled stacks that sat unused since the last call. The
// top page stays: it holds the free-list link.
static void trim_stacks(void) {
  size_t page = (size_t)sysconf(_SC_PAGESIZE);
  rt_spin_lock(&gq.lock);
  int drop = gq.low - WARM_STACKS;
  uint8_t *tail = NULL;
  if (drop > 0) {  // the bottom of the pile is what went unused
    int keep = gq.nstacks - drop;
    uint8_t **p = &gq.stacks;
    for (int i = 0; i < keep; i++) p = &STACK_LINK(*p);
    tail = *p;
    *p = NULL;
    gq.nstacks = keep;
  }
  gq.low = gq.nstacks;
  rt_spin_unlock(&gq.lock);
  while (tail) {
    uint8_t *s = tail;
    tail = STACK_LINK(s);
    os_discard(s - STACK_SIZE, STACK_SIZE - page);
    rt_spin_lock(&gq.lock);
    STACK_LINK(s) = gq.cold;
    gq.cold = s;
    gq.ncold++;
    rt_spin_unlock(&gq.lock);
  }
}

// ---- stack overflow ----

#ifdef RT_ASAN
static struct sigaction asan_segv;
#endif

static void on_segv(int sig, siginfo_t *si, void *uc) {
  (void)uc;
  rt_worker *w = self_w();
  uint8_t *a = si->si_addr;
  if (w && w->guard_lo && a >= w->guard_lo && a < w->guard_lo + GUARD_SIZE) {
    rt_out_flush_panic(false);
    static const char m[] = "panic: stack overflow\n";
    rt_write(2, (const uint8_t *)m, sizeof m - 1);
    _exit(2);
  }
#ifdef RT_ASAN
  sigaction(sig, &asan_segv, NULL);  // fault again and let ASan report it
#else
  signal(sig, SIG_DFL);  // a real crash: fault again and die as usual
#endif
}

static void install_altstack(void) {
  size_t n = 64 * 1024;
  stack_t ss = {.ss_size = n};
  ss.ss_sp = mmap(NULL, n, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
  if (ss.ss_sp != MAP_FAILED) sigaltstack(&ss, NULL);
}

// ---- run queues ----

#define LOAD(x) atomic_load_explicit(&(x), memory_order_relaxed)

// Full: move the older half to the global list.
static RT_NOINLINE void ring_overflow(rt_worker *w) {
  uint32_t h = LOAD(w->head);
  rt_spin_lock(&gq.lock);
  for (int i = 0; i < RING / 2; i++) global_push_locked(w->ring[(h + i) % RING]);
  rt_spin_unlock(&gq.lock);
  atomic_store_explicit(&w->head, h + RING / 2, memory_order_relaxed);
}

static inline void ring_push_locked(rt_worker *w, rt_task *t) {
  uint32_t tl = LOAD(w->tail);
  if (RT_UNLIKELY(tl - LOAD(w->head) >= RING)) ring_overflow(w);
  w->ring[tl % RING] = t;
  atomic_store(&w->tail, tl + 1);  // seq_cst: pairs with the idle recheck
}

// The runnable tasks of a seeded run, in no particular order. One thread.
static struct {
  rt_task **v;
  size_t len, cap;
  uint64_t points, busy;  // tasks picked; those since there last was none
  bool chose;             // there was more than one way to go on
} sq;

// rt_sched_seed starts a seeded run anew.
void rt_sched_seed(uint64_t seed) {
  workers[0].rng = (uint32_t)(seed * 0x9e3779b97f4a7c15u >> 32) | 1;
  sq.points = sq.busy = 0;
  sq.chose = false;
}

// rt_sched_chose says whether another seed could have made a difference since.
bool rt_sched_chose(void) { return sq.chose; }

static RT_NOINLINE void sq_push(rt_task *t) {
  if (sq.len == sq.cap) {
    sq.cap = sq.cap ? sq.cap * 2 : 64;
    sq.v = realloc(sq.v, sq.cap * sizeof *sq.v);
    if (!sq.v) rt_fatal("out of memory");
  }
  sq.v[sq.len++] = t;
}

static inline void ring_push(rt_worker *w, rt_task *t) {
  if (RT_UNLIKELY(rt_seeded)) {
    sq_push(t);
    return;
  }
  rt_spin_lock(&w->qlock);
  ring_push_locked(w, t);
  rt_spin_unlock(&w->qlock);
}

static inline bool ring_empty(rt_worker *w) { return LOAD(w->head) == LOAD(w->tail); }

static rt_task *ring_pop(rt_worker *w, bool fair) {
  if (ring_empty(w)) return NULL;  // only the owner adds, so this is safe
  rt_task *t = NULL;
  rt_spin_lock(&w->qlock);
  uint32_t h = LOAD(w->head), tl = LOAD(w->tail);
  if (h != tl) {
    t = w->ring[(tl - 1) % RING];
    if (!fair && !t->stack) {
      atomic_store_explicit(&w->tail, tl - 1, memory_order_relaxed);
    } else {
      t = w->ring[h % RING];
      atomic_store_explicit(&w->head, h + 1, memory_order_relaxed);
    }
  }
  rt_spin_unlock(&w->qlock);
  return t;
}

static inline void ready_on(rt_worker *w, rt_task *t) {
  if (RT_UNLIKELY(rt_seeded)) {
    sq_push(t);
    return;
  }
  rt_task *old = atomic_exchange(&w->next, t);
  if (old) ring_push(w, old);
  if (RT_UNLIKELY(rt_mt)) wake_if_needed();
}

void rt_ready(rt_task *t) { ready_on(self_w(), t); }

void rt_park(rt_task *t) {
  t->state = T_PARKED;
  switch_out(t);
}

static rt_task *global_get(rt_worker *w) {
  if (!atomic_load(&gq.count)) return NULL;
  rt_spin_lock(&w->qlock);
  rt_spin_lock(&gq.lock);
  rt_task *t = gq.head;
  if (t) {
    // Take a share: one to run now, the rest into the ring.
    int64_t n = atomic_load(&gq.count);
    int64_t take = n / ntarget + 1;
    int64_t room = RING - (int64_t)(LOAD(w->tail) - LOAD(w->head));
    if (take > n) take = n;
    if (take > RING / 2) take = RING / 2;
    if (take > room + 1) take = room + 1;
    gq.head = t->qnext;
    for (int64_t i = 1; i < take; i++) {
      rt_task *x = gq.head;
      gq.head = x->qnext;
      ring_push_locked(w, x);  // has room, so never re-enters the global list
    }
    if (!gq.head) gq.tail = NULL;
    atomic_fetch_sub(&gq.count, take);
  }
  rt_spin_unlock(&gq.lock);
  rt_spin_unlock(&w->qlock);
  return t;
}

// Called with our own ring empty.
static rt_task *steal(rt_worker *w) {
  uint32_t start = w->rng = w->rng * 1664525u + 1013904223u;
  int nw = atomic_load_explicit(&nworkers, memory_order_relaxed);
  int k = (int)((start >> 8) % (uint32_t)nw);
  for (int i = 0; i < nw; i++, k = k + 1 == nw ? 0 : k + 1) {
    rt_worker *v = &workers[k];
    if (v == w || ring_empty(v)) continue;
    rt_task *batch[RING / 2];
    rt_spin_lock(&v->qlock);
    uint32_t h = LOAD(v->head);
    uint32_t n = LOAD(v->tail) - h;
    n -= n / 2;
    if (n > RING / 2) n = RING / 2;
    for (uint32_t j = 0; j < n; j++) batch[j] = v->ring[(h + j) % RING];
    atomic_store_explicit(&v->head, h + n, memory_order_relaxed);
    rt_spin_unlock(&v->qlock);
    if (!n) continue;
    if (n > 1) {
      rt_spin_lock(&w->qlock);
      for (uint32_t j = 1; j < n; j++) ring_push_locked(w, batch[j]);
      rt_spin_unlock(&w->qlock);
    }
    return batch[0];
  }
  // Take a "next" task only from a worker that isn't getting to it: one that
  // parks right after readying runs it itself, and stealing would bounce it.
  for (int i = 0; i < nw; i++) {
    rt_worker *v = &workers[i];
    if (v == w) continue;
    rt_task *x = atomic_load(&v->next);
    if (!x) continue;
    uint64_t tick = atomic_load_explicit(&v->tick, memory_order_relaxed);
    int64_t until = rt_mono_ns() + STEAL_NEXT_NS;
    while (rt_mono_ns() < until) rt_relax();
    if (atomic_load_explicit(&v->tick, memory_order_relaxed) == tick &&
        atomic_compare_exchange_strong(&v->next, &x, NULL))
      return x;
  }
  return NULL;
}

// ---- timers ----

static void heap_set(int64_t i, rt_task *t) {
  timers.heap[i] = t;
  t->timer_idx = i;
}
static void heap_up(int64_t i, rt_task *t) {
  while (i > 0) {
    int64_t p = (i - 1) / 4;
    if (timers.heap[p]->deadline <= t->deadline) break;
    heap_set(i, timers.heap[p]);
    i = p;
  }
  heap_set(i, t);
}
static void heap_down(int64_t i, rt_task *t) {
  for (;;) {
    int64_t c = 4 * i + 1;
    if (c >= timers.len) break;
    int64_t best = c;
    for (int64_t k = c + 1; k < c + 4 && k < timers.len; k++)
      if (timers.heap[k]->deadline < timers.heap[best]->deadline) best = k;
    if (timers.heap[best]->deadline >= t->deadline) break;
    heap_set(i, timers.heap[best]);
    i = best;
  }
  heap_set(i, t);
}
static void heap_remove(int64_t i) {
  timers.heap[i]->timer_idx = -1;
  rt_task *last = timers.heap[--timers.len];
  if (i != timers.len) {
    if (i > 0 && timers.heap[(i - 1) / 4]->deadline > last->deadline) heap_up(i, last);
    else heap_down(i, last);
  }
  atomic_store(&timers.next, timers.len ? timers.heap[0]->deadline : NEVER);
}

static RT_NOINLINE void run_timers(rt_worker *w) {
  int64_t now = rt_mono_ns();
  if (atomic_load(&timers.next) > now) return;
  rt_task *batch[64];
  int n = 0;
  rt_spin_lock(&timers.lock);
  while (n < 64 && timers.len && timers.heap[0]->deadline <= now) {
    rt_task *t = timers.heap[0];
    heap_remove(0);
    if (rt_claim(t)) batch[n++] = t;
  }
  rt_spin_unlock(&timers.lock);
  for (int i = 0; i < n; i++) ring_push(w, batch[i]);
  // Also for one: this worker may now be busy for long, and another has to
  // watch the next deadline.
  if (n && rt_mt) wake_if_needed();
}

// The clock that deadlines are on. A seeded run's is virtual, and moves only
// when a timer fires.
static int64_t vnow;
int64_t rt_timer_clock(void) { return RT_UNLIKELY(rt_seeded) ? vnow : rt_mono_ns(); }
int64_t rt_deadline(int64_t ns) {
  int64_t now = rt_timer_clock();
  return ns > NEVER - 1 - now ? NEVER - 1 : now + (ns > 0 ? ns : 0);
}

// Readies t at the deadline unless something else claims it first. t has
// published its wait and will park; it must disarm after waking.
void rt_timer_arm(rt_task *t, int64_t deadline) {
  t->deadline = deadline;
  rt_spin_lock(&timers.lock);
  if (timers.len == timers.cap) {
    timers.cap = timers.cap ? timers.cap * 2 : 64;
    timers.heap = realloc(timers.heap, (size_t)timers.cap * sizeof *timers.heap);
    if (!timers.heap) rt_fatal("out of memory");
  }
  bool earlier = deadline < atomic_load(&timers.next);
  heap_up(timers.len++, t);
  atomic_store(&timers.next, timers.heap[0]->deadline);
  rt_spin_unlock(&timers.lock);
  // A sleeping worker may need a shorter timeout.
  if (earlier && rt_mt) wake_if_needed();
}

void rt_timer_disarm(rt_task *t) {
  rt_spin_lock(&timers.lock);
  if (t->timer_idx >= 0) heap_remove(t->timer_idx);
  rt_spin_unlock(&timers.lock);
}

// False if cancelled first.
bool rt_sleep_until(int64_t deadline) {
  rt_task *t = rt_current();
  if (!rt_prepare_cancellable(t)) return false;
  rt_timer_arm(t, deadline);
  rt_park(t);
  rt_timer_disarm(t);
  bool ok = atomic_load(&t->wake) != RT_CANCELLED;
  atomic_store_explicit(&t->wake, RT_RUNNING, memory_order_relaxed);
  return ok;
}

void rt_sleep_ns(int64_t ns) {
  if (ns <= 0) {
    rt_yield();
    return;
  }
  rt_sleep_until(rt_deadline(ns));
}

// ---- idle workers ----

static inline void monitor_kick(void) {
  if (RT_UNLIKELY(atomic_load(&mon.asleep))) {
    atomic_fetch_add(&mon.word, 1);
    os_futex_wake(&mon.word);
  }
}

static RT_NOINLINE void wake_one(void) {
  int zero = 0;
  if (!atomic_compare_exchange_strong(&idle.spinning, &zero, 1)) return;
  rt_spin_lock(&idle.lock);
  rt_worker *w = idle.head;
  if (w) {
    idle.head = w->idle_next;
    w->on_idle = false;
    w->spinning = true;
    atomic_fetch_sub(&idle.count, 1);
  }
  rt_spin_unlock(&idle.lock);
  if (!w) {
    atomic_fetch_sub(&idle.spinning, 1);
    return;
  }
  atomic_store(&w->park, 1);
  os_futex_wake(&w->park);
  if (atomic_load(&poller) == w) rt_poll_break();
  monitor_kick();
}

// Leaves the idle list unless a waker already took us off it.
static void idle_leave(rt_worker *w) {
  rt_spin_lock(&idle.lock);
  if (w->on_idle) {
    rt_worker **p = &idle.head;
    while (*p != w) p = &(*p)->idle_next;
    *p = w->idle_next;
    w->on_idle = false;
    atomic_fetch_sub(&idle.count, 1);
  }
  rt_spin_unlock(&idle.lock);
  monitor_kick();
}

static bool has_work(rt_worker *self) {
  if (atomic_load(&gq.count)) return true;
  if (atomic_load(&timers.next) != NEVER && atomic_load(&timers.next) <= rt_mono_ns()) return true;
  int nw = atomic_load(&nworkers);
  for (int i = 0; i < nw; i++) {
    rt_worker *v = &workers[i];
    if (atomic_load(&v->head) != atomic_load(&v->tail)) return true;
    rt_task *x = atomic_load(&v->next);
    if (!x) continue;
    if (v == self || nw == 1) return true;
    // A busy worker's "next" counts only if it is stuck there.
    uint64_t tick = atomic_load(&v->tick);
    int64_t until = rt_mono_ns() + STEAL_NEXT_NS;
    while (rt_mono_ns() < until) rt_relax();
    if (atomic_load(&v->tick) == tick && atomic_load(&v->next) == x) return true;
  }
  return false;
}

static void stop_spinning(rt_worker *w) {
  w->spinning = false;
  if (atomic_fetch_sub(&idle.spinning, 1) == 1) wake_if_needed();
}

// Workers whose thread is in a blocking system call.
static int count_blocking(void) {
  int n = 0, nw = atomic_load(&nworkers);
  for (int i = 0; i < nw; i++) n += atomic_load(&workers[i].blocking) & 1;
  return n;
}

// Sleeps as a retired spare if there are more workers than wanted and someone
// else is awake to notice a deadlock. Returns when called back.
static RT_NOINLINE void retire(rt_worker *w) {
  int blocked = count_blocking();
  rt_spin_lock(&idle.lock);
  int active = atomic_load(&nactive);
  bool go = active - blocked > ntarget && atomic_load(&idle.count) < active - 1;
  if (go) {
    atomic_store(&w->park, 0);
    w->idle_next = idle.retired;
    idle.retired = w;
    atomic_store(&nactive, active - 1);
  }
  rt_spin_unlock(&idle.lock);
  if (go)
    while (!atomic_load(&w->park)) os_futex_wait(&w->park, 0, NEVER);
}

static void ready_ring(rt_task *t, void *w) { ring_push(w, t); }

// A look at the descriptors without waiting, when nobody sleeps watching them. True if it
// queued something.
static RT_NOINLINE bool poll_now(rt_worker *w) {
  if (atomic_load_explicit(&poller, memory_order_relaxed)) return false;
  rt_poll_event ev[RT_POLL_EVENTS];
  int n = rt_poll_wait(ev, 0);
  atomic_store_explicit(&polled_at, rt_mono_ns(), memory_order_relaxed);
  if (!n) return false;
  int woken = rt_poll_dispatch(ev, n, ready_ring, w);
  if (woken > 1 && rt_mt) wake_if_needed();
  return woken > 0;
}

static inline bool poll_wanted(void) {
  return RT_UNLIKELY(atomic_load_explicit(&rt_poll_waiters, memory_order_acquire) > 0);
}

// Instead of the futex, if tasks wait for descriptors and no one else is
// watching them. False: the caller sleeps as usual.
static bool poll_sleep(rt_worker *w, int64_t deadline) {
  if (!atomic_load(&rt_poll_waiters)) return false;
  rt_worker *none = NULL;
  if (!atomic_compare_exchange_strong(&poller, &none, w)) return false;
  rt_poll_event ev[RT_POLL_EVENTS];
  int n = 0;
  // Pairs with wake_one: it sets park, then looks at poller.
  if (!atomic_load(&w->park)) n = rt_poll_wait(ev, deadline);
  atomic_store(&poller, NULL);
  idle_leave(w);
  atomic_store_explicit(&polled_at, rt_mono_ns(), memory_order_relaxed);
  // With more than one task woken, others should share them. A lone one is run
  // here without the cost of waking a thread; should it compute for long, the
  // monitor looks at the descriptors within 10 ms.
  if (n && rt_poll_dispatch(ev, n, ready_ring, w) > 1 && rt_mt) wake_if_needed();
  return true;
}

static RT_NOINLINE rt_task *find_task_slow(rt_worker *w) {
  for (;;) {
    if (atomic_load_explicit(&timers.next, memory_order_relaxed) != NEVER) run_timers(w);
    rt_task *t = atomic_exchange(&w->next, NULL);
    if (t || (t = ring_pop(w, false)) || (t = global_get(w))) return t;
    if (poll_wanted() && poll_now(w)) continue;
    if (atomic_load_explicit(&nworkers, memory_order_relaxed) > 1 && can_spin) {
      if (!w->spinning && 2 * atomic_load(&idle.spinning) < atomic_load(&nactive) - atomic_load(&idle.count)) {
        w->spinning = true;
        atomic_fetch_add(&idle.spinning, 1);
      }
      if (w->spinning) {
        int64_t until = rt_mono_ns() + SPIN_NS;
        do {
          if ((t = global_get(w)) || (t = steal(w))) return t;
          if (atomic_load_explicit(&timers.next, memory_order_relaxed) <= rt_mono_ns()) break;
          for (int i = 0; i < 32; i++) rt_relax();
        } while (rt_mono_ns() < until);
        w->spinning = false;
        atomic_fetch_sub(&idle.spinning, 1);
      }
    }
    if (RT_UNLIKELY(atomic_load_explicit(&nactive, memory_order_relaxed) > ntarget)) retire(w);
    // Announce idleness, then look again so no push is missed.
    rt_spin_lock(&idle.lock);
    atomic_store(&w->park, 0);
    w->on_idle = true;
    w->idle_next = idle.head;
    idle.head = w;
    atomic_fetch_add(&idle.count, 1);
    rt_spin_unlock(&idle.lock);
    if (!has_work(w)) {
      int64_t deadline = atomic_load(&timers.next);
      if (deadline == NEVER && atomic_load(&idle.count) == atomic_load(&nactive) &&
          !atomic_load(&rt_poll_waiters)) {
        // Nothing is running, queued or due, so nothing can ever wake.
        rt_spin_lock(&idle.lock);
        bool dead = atomic_load(&idle.count) == atomic_load(&nactive) &&
                    atomic_load(&timers.next) == NEVER &&
                    !atomic_load(&rt_poll_waiters) && !has_work(w);
        rt_spin_unlock(&idle.lock);
        if (dead) {
          if (atomic_load(&gq.nstarved)) rt_fatal("out of memory: cannot allocate a task stack");
          rt_fatal("all tasks are asleep - deadlock!");
        }
      }
      if (poll_sleep(w, deadline)) continue;
      while (!atomic_load(&w->park)) {
        os_futex_wait(&w->park, 0, deadline);
        if (deadline != NEVER && rt_mono_ns() >= deadline) break;
      }
    }
    idle_leave(w);
  }
}

// The seeded scheduler's clock is virtual: the earliest sleeper wakes when
// nothing else can run, or when something always can for long, so that a polling
// loop isn't stuck.
static void seeded_timer(void) {
  rt_task *t = NULL;
  rt_spin_lock(&timers.lock);
  while (!t && timers.len) {
    rt_task *x = timers.heap[0];
    heap_remove(0);
    if (rt_claim(x)) t = x;
    if (t && t->deadline > vnow) vnow = t->deadline;
  }
  rt_spin_unlock(&timers.lock);
  if (t) sq_push(t);
}

#define GRACE_MIN 10000000
#define GRACE_MAX 100000000

static RT_NOINLINE rt_task *seeded_find(rt_worker *w) {
  sq.points++;
  sq.busy = sq.len ? sq.busy + 1 : 0;
  if (sq.busy == 1024) {
    seeded_timer();
    sq.busy = 0;
  }
  while (gq.head) {  // tasks that waited for a stack
    sq_push(gq.head);
    gq.head = gq.head->qnext;
    atomic_fetch_sub(&gq.count, 1);
  }
  gq.tail = NULL;
  if (poll_wanted() && (!sq.len || sq.points % 64 == 0)) {
    // Real descriptors: give them a moment before a virtual timer fires. macOS
    // delivers even to this machine from a thread of the kernel's own, so what
    // was just sent may be on its way. An event may be for nobody: look again.
    rt_poll_event ev[RT_POLL_EVENTS];
    int64_t until = 0, next = atomic_load(&timers.next);
    if (!sq.len) {
      int64_t gap = next - vnow;
      until = next == NEVER ? NEVER : rt_mono_ns() + (gap < GRACE_MIN ? GRACE_MIN : gap > GRACE_MAX ? GRACE_MAX : gap);
    }
    do rt_poll_dispatch(ev, rt_poll_wait(ev, until), ready_ring, w);
    while (!sq.len && (until == NEVER || rt_mono_ns() < until));
  }
  if (!sq.len) seeded_timer();
  if (!sq.len) {
    if (atomic_load(&gq.nstarved)) rt_fatal("out of memory: cannot allocate a task stack");
    rt_fatal("all tasks are asleep - deadlock!");
  }
  if (sq.len > 1) sq.chose = true;
  size_t i = (size_t)(((uint64_t)rt_rand() * sq.len) >> 32);
  rt_task *t = sq.v[i];
  sq.v[i] = sq.v[--sq.len];
  return t;
}

static inline rt_task *find_task(rt_worker *w) {
  rt_task *t;
  if (RT_UNLIKELY(rt_seeded)) return seeded_find(w);
  uint64_t tick = atomic_load_explicit(&w->tick, memory_order_relaxed) + 1;
  atomic_store_explicit(&w->tick, tick, memory_order_relaxed);
  if (RT_UNLIKELY(atomic_load_explicit(&timers.next, memory_order_relaxed) != NEVER)) run_timers(w);
  if (RT_UNLIKELY(tick % 61 == 0)) {
    if (poll_wanted()) poll_now(w);
    if ((t = global_get(w))) goto found;
  }
  // "next" first, but not forever: two tasks readying each other must not
  // starve the ring.
  if (atomic_load_explicit(&w->next, memory_order_relaxed)) {
    if (w->next_run < 61) {
      if ((t = atomic_exchange(&w->next, NULL))) {
        w->next_run++;
        goto found;
      }
    } else if ((t = ring_pop(w, true)) || (t = global_get(w))) {
      w->next_run = 0;
      goto found;
    }
  }
  w->next_run = 0;
  if ((t = ring_pop(w, tick % 31 == 0))) goto found;
  t = find_task_slow(w);
found:
  if (RT_UNLIKELY(w->spinning)) stop_spinning(w);
  return t;
}

static void finish(rt_worker *w, rt_task *t);
static inline void scope_join(rt_scope *s, rt_task *t);
static _Noreturn void die(void);

static _Noreturn void schedule(rt_worker *w) {
  for (;;) {
    rt_task *t = find_task(w);
    if (RT_UNLIKELY(!t->stack)) {
      if (!(t->stack = stack_get(w))) {
        rt_spin_lock(&gq.lock);
        t->qnext = NULL;
        if (gq.starved_tail) gq.starved_tail->qnext = t;
        else gq.starved = t;
        gq.starved_tail = t;
        atomic_fetch_add(&gq.nstarved, 1);
        rt_spin_unlock(&gq.lock);
        continue;
      }
      ctx_init(t);
    }
    for (unsigned i = 0; atomic_load_explicit(&t->on_cpu, memory_order_acquire); i++) {
      if (i < 1000) rt_relax();
      else sched_yield();
    }
    atomic_store_explicit(&t->on_cpu, 1, memory_order_relaxed);
    t->state = T_RUNNING;
    w->cur = t;
    w->guard_lo = t->guard;
#ifdef RT_TSAN
    if (!t->fiber) t->fiber = __tsan_create_fiber(0);
    __tsan_switch_to_fiber(t->fiber, 0);
#endif
#ifdef RT_ASAN
    size_t stack_len = t->scope ? STACK_SIZE : ROOT_STACK_SIZE;
    if (!t->started) {  // the last user of this stack left its redzones behind
      t->started = true;
      __asan_unpoison_memory_region(t->stack - stack_len, stack_len);
    }
    // Parked inside a coroutine: it goes on on that stack, not its own.
    uint8_t *lo = t->guard + GUARD_SIZE;
    if (lo != t->stack - stack_len) stack_len = STACK_SIZE;
    __sanitizer_start_switch_fiber(&w->fake_stack, lo, stack_len);
#endif
    rt_ctx_switch(&w->sched_sp, t->sp);
#ifdef RT_ASAN
    __sanitizer_finish_switch_fiber(w->fake_stack, NULL, NULL);
#endif
    w->cur = NULL;
    w->guard_lo = NULL;
    uint8_t state = t->state;
    atomic_store_explicit(&t->on_cpu, 0, memory_order_release);
    // A parked task may already be running elsewhere: don't touch it.
    if (state == T_DONE) finish(w, t);
    else if (state == T_YIELDED) {
      ring_push(w, t);
      if (rt_mt) wake_if_needed();
    }
  }
}

// ---- coroutines ----
// A second stack that the current task switches to and back, with no
// scheduling. The task may block or move threads while on it.

typedef struct rt_coro {
  void *sp, *ret_sp;  // its own while suspended, the resumer's while running
  uint8_t *stack;     // NULL before the first resume and after the end
  rt_entry1_fn entry;
  void *arg;
  // The bottom of its scope chain; the parent is the resumer's scope, so that
  // cancellation reaches what blocks in here.
  rt_scope base;
  struct rt_coro *outer;  // the one its resumer runs in
  rt_held *held;          // locks taken in here
  bool done;
  bool died;     // by a panic
  rt_task *task; // of a guarded call (see rt_guard), the one that made it
#ifdef RT_TSAN
  void *fiber, *ret_fiber;
#endif
#ifdef RT_ASAN
  void *fake, *ret_fake;
  uint8_t *ret_lo;
  size_t ret_len;
#endif
} rt_coro;

void *rt_coro_new(void *entry, void *arg) {
  rt_coro *c = rt_alloc_zeroed(sizeof *c);
  c->entry = (rt_entry1_fn)entry;
  c->arg = arg;
  return c;
}

// The base scope is linked under the resumer's only while running.
static void coro_unlink(rt_coro *c) {
  rt_scope *s = &c->base, *p = s->parent;
  if (p && atomic_load_explicit(&s->registered, memory_order_relaxed) == 2) {
    rt_spin_lock(&p->lock);
    if (s->sib_prev) s->sib_prev->sib_next = s->sib_next;
    else p->children = s->sib_next;
    if (s->sib_next) s->sib_next->sib_prev = s->sib_prev;
    rt_spin_unlock(&p->lock);
    s->sib_next = s->sib_prev = NULL;
    atomic_store_explicit(&s->registered, 0, memory_order_relaxed);
  }
}

static void coro_switch_back(rt_coro *c) {
#ifdef RT_TSAN
  __tsan_switch_to_fiber(c->ret_fiber, 0);
#endif
#ifdef RT_ASAN
  // To ASan a guarded call never left the stack it is on.
  if (!c->task) __sanitizer_start_switch_fiber(c->done ? NULL : &c->fake, c->ret_lo, c->ret_len);
#endif
  rt_ctx_switch(&c->sp, c->ret_sp);
#ifdef RT_ASAN
  __sanitizer_finish_switch_fiber(c->fake, NULL, NULL);
#endif
}

static void coro_main(void *arg) {
  rt_coro *c = arg;
#ifdef RT_ASAN
  if (!c->task) __sanitizer_finish_switch_fiber(NULL, NULL, NULL);
#endif
  c->entry(c->arg);
  c->done = true;
  coro_switch_back(c);
  __builtin_trap();
}

static _Noreturn void unwind(rt_task *t);

// Runs the coroutine to its next yield (true) or to its end (false).
bool rt_coro_resume(void *co) {
  rt_coro *c = co;
  if (c->done) return false;
  rt_task *t = rt_current();
  if (!c->stack) {
    if (!(c->stack = stack_get(self_w()))) rt_fatal("out of memory: cannot allocate a coroutine stack");
    c->sp = ctx_make(c->stack, coro_main, c);
#ifdef RT_ASAN
    __asan_unpoison_memory_region(c->stack - STACK_SIZE, STACK_SIZE);
#endif
#ifdef RT_TSAN
    c->fiber = __tsan_create_fiber(0);
#endif
  }
  rt_scope *scope = t->cur_scope;
  uint8_t *guard = t->guard;
  c->outer = t->co;
  t->co = c;
  c->base.parent = scope;
  t->cur_scope = &c->base;
  t->guard = self_w()->guard_lo = c->stack - STACK_SIZE - GUARD_SIZE;
#ifdef RT_TSAN
  c->ret_fiber = __tsan_get_current_fiber();
  t->fiber = c->fiber;
  __tsan_switch_to_fiber(c->fiber, 0);
#endif
#ifdef RT_ASAN
  size_t own = t->scope ? STACK_SIZE : ROOT_STACK_SIZE;
  c->ret_lo = guard + GUARD_SIZE;
  c->ret_len = c->ret_lo == t->stack - own ? own : STACK_SIZE;
  __sanitizer_start_switch_fiber(&c->ret_fake, c->stack - STACK_SIZE, STACK_SIZE);
#endif
  rt_ctx_switch(&c->ret_sp, c->sp);
#ifdef RT_ASAN
  __sanitizer_finish_switch_fiber(c->ret_fake, NULL, NULL);
#endif
#ifdef RT_TSAN
  t->fiber = c->ret_fiber;
#endif
  coro_unlink(c);
  t->cur_scope = scope;
  t->co = c->outer;
  t->guard = self_w()->guard_lo = guard;
  if (!c->done) return true;
  stack_put(self_w(), c->stack);
  c->stack = NULL;
  if (RT_UNLIKELY(c->died)) unwind(t);
  return false;
}

void rt_coro_yield(void *co) {
  rt_coro *c = co;
  if (rt_current()->cur_scope != &c->base) rt_panic_msg("yield inside a task scope");
  coro_switch_back(c);
}

bool rt_coro_suspended(void *co) {
  rt_coro *c = co;
  return c->stack && !c->done;
}

void rt_coro_free(void *co) {
#ifdef RT_TSAN
  if (((rt_coro *)co)->fiber) __tsan_destroy_fiber(((rt_coro *)co)->fiber);
#endif
  rt_free(co, sizeof(rt_coro));
}

// ---- panics that end one call, not the program ----
// rt_guard runs a function as a coroutine that never yields. Its stack is the
// rest of the one it is called on, so it needs no memory, and leaving it part way
// is only a switch back. A panic under it, also in a task started there, ends just that call:
// nothing is unwound and no drop or defer runs. The tasks of the call are
// cancelled and waited for, since they may hold pointers into its stacks, and
// then the stacks are abandoned. Locks it held are poisoned. A generator that is
// suspended then keeps its stack: it may belong to someone else by now.
//
// The panic ends each stack from the inside out: a coroutine makes its resumer
// panic, and a task the owner of its scope, which sees DIED when it joins.

RT_HIDDEN _Atomic bool rt_guards;

// Whether a panic of the current task can be contained; *first if it is the
// first of its call, which is the one to report.
bool rt_panic_guarded(bool *first) {
  rt_worker *w = self_w();
  if (!RT_GUARDS() || !w || !w->cur || !w->cur->region) return false;
  *first = !(atomic_fetch_or(&w->cur->region->base.cancelled, DIED | CANCELLED) & DIED);
  return true;
}

// Ends the current task, whose panic has been reported.
_Noreturn void rt_panic_unwind(void) {
  rt_task *t = rt_current();
  rt_coro *g = t->region;
  // First the locks: tasks to be waited for below may be after them.
  for (rt_coro *c = t->co;; c = c->outer) {
    rt_held **h = c ? &c->held : &t->held;
    while (*h) {
      rt_held *n = *h;
      *h = n->next;
      rt_held_drop(n);
    }
    if (!c || c == g) break;
  }
  rt_scope_cancel(&g->base);
  if (g->task != t) {  // it belongs to a scope outside, so that didn't reach it
    uint32_t e = RT_WAIT_CANCEL;
    if (atomic_compare_exchange_strong(&g->task->wake, &e, RT_CANCELLED)) rt_ready(g->task);
  }
  unwind(t);
}

static _Noreturn void unwind(rt_task *t) {
  for (;;) {
    rt_scope *s = t->cur_scope;
    rt_coro *c = t->co;
    if (c && s == &c->base) {
      c->died = c->done = true;
      coro_switch_back(c);
      __builtin_trap();
    }
    if (s == t->scope) break;
    rt_scope_cancel(s);
    scope_join(s, t);
  }
  t->died = 1;
  atomic_fetch_or(&t->scope->cancelled, DIED);
  t->state = T_DONE;
  switch_out(t);
  __builtin_trap();
}

// Something the current task needs died in a panic, and so does the task.
static RT_NOINLINE _Noreturn void die(void) {
  // Only reported if it is the first panic here: the handle came from elsewhere.
  rt_panic_msg("wait for a task that panicked");
}

// Calls fn(arg); false if it panicked. Then what fn could change is unspecified,
// except behind a lock.
#if defined(RT_TSAN) || defined(RT_ASAN)
#define SWITCH_ROOM (32 * 1024)
#else
#define SWITCH_ROOM 512
#endif

RT_NOINLINE bool rt_guard(void *fn, void *arg) {
  rt_task *t = rt_current();
  rt_coro c = {.entry = (rt_entry1_fn)fn, .arg = arg, .task = t, .outer = t->co};
  if (RT_UNLIKELY(!RT_GUARDS())) atomic_store(&rt_guards, true);
  rt_coro *region = t->region;
  c.base.parent = t->cur_scope;
  t->region = t->co = &c;
  t->cur_scope = &c.base;
  uint8_t *sp;
#ifdef __x86_64__
  __asm__("movq %%rsp, %0" : "=r"(sp));
#else
  __asm__("mov %0, sp" : "=r"(sp));
#endif
  // Room for what the switch saves, and here for the sanitizer's calls before it.
  // No signal gets in the way: their handlers have a stack of their own.
  sp -= SWITCH_ROOM;
  c.sp = ctx_make(sp - (uintptr_t)sp % 16, coro_main, &c);
#ifdef RT_TSAN
  c.fiber = __tsan_create_fiber(0);
  c.ret_fiber = __tsan_get_current_fiber();
  t->fiber = c.fiber;
  __tsan_switch_to_fiber(c.fiber, 0);
#endif
  rt_ctx_switch(&c.ret_sp, c.sp);
#ifdef RT_TSAN
  t->fiber = c.ret_fiber;
  __tsan_destroy_fiber(c.fiber);
#endif
#ifdef RT_ASAN
  if (c.died) {  // the frames left behind have redzones
    uint8_t *lo = t->guard + GUARD_SIZE;
    __asan_unpoison_memory_region(lo, (size_t)(sp - lo));
  }
#endif
  coro_unlink(&c);
  t->cur_scope = c.base.parent;
  t->co = c.outer;
  t->region = region;
  return !c.died;
}

// Called with the lock taken. The node is in the caller's frame.
void rt_held_add(rt_held *n, void *lock, int64_t kind) {
  rt_task *t = rt_current();
  rt_held **h = t->co ? &t->co->held : &t->held;
  n->lock = lock;
  n->kind = kind;
  n->next = *h;
  if (*h) (*h)->prev = &n->next;
  n->prev = h;
  *h = n;
}

// ---- start-up ----

static void *worker_main(void *arg) {
  rt_worker *w = arg;
  rt_worker **p;
  RT_TLS_ADDR(rt_tls_worker, p);
  *p = w;
  install_altstack();
#ifdef RT_TSAN
  w->fiber = __tsan_get_current_fiber();
#endif
  schedule(w);
}

// ---- monitor ----

static bool start_thread(rt_worker *w) {
  pthread_attr_t attr;
  pthread_attr_init(&attr);
  pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
  bool ok = pthread_create(&w->thread, &attr, worker_main, w) == 0;
  pthread_attr_destroy(&attr);
  return ok;
}

static void activate_spare(void) {
  rt_spin_lock(&idle.lock);
  rt_worker *w = idle.retired;
  bool fresh = false;
  if (w) {
    idle.retired = w->idle_next;
  } else {
    int n = atomic_load(&nworkers);
    if (n < MAX_WORKERS) {
      w = &workers[n];
      w->rng = (uint32_t)n * 2654435761u + 1;
      atomic_store(&nworkers, n + 1);
      fresh = true;
    }
  }
  if (w) atomic_fetch_add(&nactive, 1);
  rt_spin_unlock(&idle.lock);
  if (!w) return;
  if (fresh) {
    if (!start_thread(w)) atomic_fetch_sub(&nactive, 1);  // an empty slot stays
  } else {
    atomic_store(&w->park, 1);
    os_futex_wake(&w->park);
  }
}

static bool work_queued(void) {
  if (atomic_load(&gq.count)) return true;
  int nw = atomic_load(&nworkers);
  for (int i = 0; i < nw; i++)
    if (atomic_load(&workers[i].head) != atomic_load(&workers[i].tail) ||
        atomic_load(&workers[i].next))
      return true;
  return false;
}

static void ready_global(rt_task *t, void *unused) {
  (void)unused;
  rt_spin_lock(&gq.lock);
  global_push_locked(t);
  rt_spin_unlock(&gq.lock);
}

static void *monitor_main(void *arg) {
  (void)arg;
  int64_t trimmed = rt_mono_ns();
  for (;;) {
    int64_t now = rt_mono_ns();
    int64_t due = atomic_load(&timers.next);
    if (due != NEVER) due += LATE_NS;
    if (now - trimmed >= TRIM_NS) {
      trim_stacks();
      if (atomic_load(&surplus_pool.n) > 0) unmap_surplus(&surplus_pool.lock, &surplus_pool.head, &surplus_pool.n, &live_stacks, STACK_SIZE + GUARD_SIZE);
      trimmed = now;
    }
    uint32_t seq = atomic_load(&mon.word);
    atomic_store(&mon.asleep, true);
    if (atomic_load(&idle.count) == atomic_load(&nactive) && due > now) {
      // Everyone sleeps. Whoever wakes first wakes us.
      rt_spin_lock(&gq.lock);
      if (gq.nstacks > WARM_STACKS && now + TRIM_NS < due) due = now + TRIM_NS;
      if (atomic_load(&surplus_pool.n) > 0 && now + TRIM_NS < due) due = now + TRIM_NS;
      rt_spin_unlock(&gq.lock);
      os_futex_wait(&mon.word, seq, due);
      atomic_store(&mon.asleep, false);
      continue;
    }
    atomic_store(&mon.asleep, false);
    int64_t pause = due <= now ? LATE_NS : due - now < MONITOR_NS ? due - now : MONITOR_NS;
    struct timespec ts = {.tv_nsec = pause};
    nanosleep(&ts, NULL);

    int blocked = 0, nw = atomic_load(&nworkers);
    for (int i = 0; i < nw; i++) {
      uint32_t b = atomic_load(&workers[i].blocking);
      if (b & 1 && b == workers[i].seen_blocking) blocked++;  // since the last look
      workers[i].seen_blocking = b;
    }
    // Every worker computing: nobody is looking at the descriptors.
    if (atomic_load(&rt_poll_waiters) && !atomic_load(&poller) &&
        rt_mono_ns() - atomic_load(&polled_at) >= MONITOR_NS) {
      rt_poll_event ev[RT_POLL_EVENTS];
      int n = rt_poll_wait(ev, 0);
      atomic_store(&polled_at, rt_mono_ns());
      if (rt_poll_dispatch(ev, n, ready_global, NULL)) {
        if (atomic_load(&idle.count) > 0) wake_one();
        else if (atomic_load(&nactive) - blocked < ntarget + MAX_SPARES) activate_spare();
      }
    }
    due = atomic_load(&timers.next);
    bool late = due != NEVER && due + LATE_NS <= rt_mono_ns();
    if (!late && !(blocked && work_queued())) continue;
    if (atomic_load(&idle.count) > 0) wake_one();
    else if (atomic_load(&nactive) - blocked < ntarget + (late ? MAX_SPARES : 0)) activate_spare();
  }
}

static int cpu_count(void) { return os_cpu_count(); }
int64_t rt_num_cpus(void) { return cpu_count(); }

static RT_COLD void start_workers(void) {
  // Always two or more, so one blocked in a read doesn't stop the rest.
  int n = cpu_count();
  if (n < 2) n = 2;
  const char *env = getenv("ALLOY_THREADS");
  if (env && atoi(env) > 0) n = atoi(env);
  if (n > MAX_WORKERS) n = MAX_WORKERS;
  for (int i = 1; i < n; i++) workers[i].rng = (uint32_t)i * 2654435761u + 1;
  can_spin = cpu_count() > 1;
  ntarget = n;
  nworkers = n;  // before any thread exists
  nactive = n;
  rt_mt = true;
  for (int i = 1; i < n; i++)
    if (!start_thread(&workers[i])) {
      if (i == 1) rt_fatal("cannot create a thread");
      // The missing ones are never idle, so count them out of deadlock checks.
      nworkers = nactive = ntarget = i;
      break;
    }
  pthread_t m;
  if (!mon.running && pthread_create(&m, NULL, monitor_main, NULL) == 0) {
    mon.running = true;
    pthread_detach(m);
  }
}

void rt_yield(void) {
  rt_task *t = rt_current();
  t->state = T_YIELDED;
  switch_out(t);
}

void rt_before_block(void) {
  if (!rt_mt || rt_seeded) return;
  rt_worker *w = self_w();
  rt_task *t = atomic_exchange(&w->next, NULL);
  if (t) ring_push(w, t);
  if (atomic_load(&w->head) != atomic_load(&w->tail)) wake_if_needed();
  rt_block_enter();
}

void rt_block_enter(void) {
  if (rt_mt) atomic_fetch_add(&self_w()->blocking, 1);
}
void rt_block_exit(void) {
  if (rt_mt) atomic_fetch_add_explicit(&self_w()->blocking, 1, memory_order_release);
}
void rt_after_block(void) {
  if (!rt_seeded) rt_block_exit();
}

void rt_sched_point_slow(void) {
  if (sq.len) sq.chose = true;
  if (rt_rand() & 1) rt_yield();
}

// ---- tasks and scopes ----

static rt_task *task_alloc(rt_entry_fn entry, int64_t env_size, int64_t result_size,
                           rt_drop_fn drop_result) {
  int64_t env = (env_size + 15) & ~(int64_t)15;
  int64_t size = HDR + env + result_size;
  rt_task *t = rt_alloc(size);
  memset(t, 0, sizeof *t);
  t->entry = entry;
  t->drop_result = drop_result;
  t->size = size;
  t->result_off = HDR + env;
  t->timer_idx = -1;
  return t;
}

static void task_unref(rt_task *t) {
  if (atomic_fetch_sub_explicit(&t->refs, 1, memory_order_acq_rel) != 1) return;
#ifdef RT_TSAN
  if (t->fiber) __tsan_destroy_fiber(t->fiber);
#endif
  rt_free(t, t->size);
}

void rt_task_release(void *task) {
  drop_if_second(task);
  task_unref(task);
}

void rt_scope_init(void *scope) {
  rt_scope *s = scope;
  memset(s, 0, sizeof *s);
  rt_task *t = rt_current();
  s->parent = t->cur_scope;
  t->cur_scope = s;
}

// Links s (and any unlinked scopes above it) under its parent, so a cancel
// from above can find the tasks inside. Several tasks may race to do it.
static void scope_register(rt_scope *s) {
  if (atomic_load_explicit(&s->registered, memory_order_acquire) == 2) return;
  uint32_t none = 0;
  if (!atomic_compare_exchange_strong(&s->registered, &none, 1)) {
    while (atomic_load_explicit(&s->registered, memory_order_acquire) != 2) sched_yield();
    return;
  }
  rt_scope *p = s->parent;
  if (p) {
    scope_register(p);
    rt_spin_lock(&p->lock);
    s->sib_next = p->children;
    if (p->children) p->children->sib_prev = s;
    p->children = s;
    rt_spin_unlock(&p->lock);
  }
  atomic_store_explicit(&s->registered, 2, memory_order_release);
}

static RT_NOINLINE void task_link(rt_task *t) {
  rt_scope *s = t->scope;
  t->linked = 1;
  if (!s) return;  // the root
  scope_register(s);
  rt_spin_lock(&s->lock);
  t->snext = s->tasks;
  if (s->tasks) s->tasks->sprev = t;
  s->tasks = t;
  rt_spin_unlock(&s->lock);
}

void rt_task_link_once(rt_task *t) {
  if (RT_UNLIKELY(!t->linked)) task_link(t);
}

static void cancel_walk(rt_scope *s) {
  rt_spin_lock(&s->lock);
  for (rt_task *t = s->tasks; t; t = t->snext) {
    uint32_t e = RT_WAIT_CANCEL;
    if (atomic_compare_exchange_strong(&t->wake, &e, RT_CANCELLED)) rt_ready(t);
  }
  for (rt_scope *c = s->children; c; c = c->sib_next) cancel_walk(c);
  rt_spin_unlock(&s->lock);
}

void rt_scope_cancel(void *scope) {
  rt_scope *s = scope;
  atomic_fetch_or(&s->cancelled, CANCELLED);
  cancel_walk(s);
}

static inline void scope_join(rt_scope *s, rt_task *t) {
  if (atomic_load_explicit(&s->pending, memory_order_acquire)) {
    s->owner = t;
    // The task that takes pending to zero wakes us, if it sees the flag.
    if (atomic_fetch_or(&s->pending, OWNER_WAITS) != 0) rt_park(t);
    atomic_store_explicit(&s->pending, 0, memory_order_relaxed);
  }
  if (atomic_load_explicit(&s->registered, memory_order_relaxed) == 2 && s->parent) {
    rt_scope *p = s->parent;
    rt_spin_lock(&p->lock);
    if (s->sib_prev) s->sib_prev->sib_next = s->sib_next;
    else p->children = s->sib_next;
    if (s->sib_next) s->sib_next->sib_prev = s->sib_prev;
    rt_spin_unlock(&p->lock);
  }
  if (t->cur_scope == s) t->cur_scope = s->parent;
}

void rt_scope_join(void *scope) {
  rt_scope *s = scope;
  rt_task *t = rt_current();
  scope_join(s, t);
  // What a task that panicked was to do hasn't been done.
  if (RT_UNLIKELY(atomic_load_explicit(&s->cancelled, memory_order_relaxed) & DIED)) die();
}

bool rt_task_cancelled(rt_task *t) {
  for (rt_scope *s = t->cur_scope; s; s = s->parent)
    if (atomic_load(&s->cancelled)) return true;
  return false;
}
bool rt_cancelled(void) { return rt_task_cancelled(rt_current()); }

void *rt_task_new(void *scope, rt_entry_fn entry, int64_t env_size, int64_t result_size,
                  rt_drop_fn drop_result) {
  rt_task *t = task_alloc(entry, env_size, result_size, drop_result);
  atomic_store_explicit(&t->refs, 2, memory_order_relaxed);
  t->scope = t->cur_scope = scope;
  if (RT_UNLIKELY(RT_GUARDS())) t->region = rt_current()->region;
  return t;
}

void *rt_task_env(void *task) { return (char *)task + HDR; }

void rt_task_start(void *task) {
  rt_task *t = task;
  atomic_fetch_add_explicit(&t->scope->pending, 1, memory_order_relaxed);
  if (RT_UNLIKELY(!rt_mt)) start_workers();
  rt_ready(t);
  rt_sched_point();
}

// On the scheduler, after the task has left its stack for good.
static void finish(rt_worker *w, rt_task *t) {
  // (The root task exits the process and never gets here.)
  stack_put(w, t->stack);
  t->stack = NULL;
  rt_task *waiter = atomic_exchange(&t->waiter, WAITER_DONE);
  if (waiter) ready_on(w, waiter);
  rt_scope *s = t->scope;
  if (t->linked) {
    rt_spin_lock(&s->lock);
    if (t->sprev) t->sprev->snext = t->snext;
    else s->tasks = t->snext;
    if (t->snext) t->snext->sprev = t->sprev;
    rt_spin_unlock(&s->lock);
  }
  // Unless the owner is waiting for this very task, the scope's frame may be
  // gone after the decrement.
  if (atomic_fetch_sub_explicit(&s->pending, 1, memory_order_acq_rel) == (OWNER_WAITS | 1))
    ready_on(w, s->owner);
  task_unref(t);
}

void *rt_task_wait(void *task) {
  rt_task *t = task;
  if (atomic_exchange(&t->waited, 1)) rt_panic_msg("wait called twice on a task");
  rt_sched_point();
  if (atomic_load_explicit(&t->waiter, memory_order_acquire) != WAITER_DONE) {
    rt_task *me = rt_current(), *none = NULL;
    if (atomic_compare_exchange_strong(&t->waiter, &none, me)) rt_park(me);
  }
  if (RT_UNLIKELY(t->died)) die();
  t->taken = 1;
  return (char *)t + t->result_off;
}

static int32_t exit_code;
static void root_entry(void *env, void *result) {
  (void)env;
  (void)result;
  exit_code = alloy_main();
  rt_exit(exit_code);
}

// Without guard advice each stack costs two mappings; stop well short of the
// limit so the rest of the program can still map memory.
static void init_limits(void) {
  void *m = mmap(NULL, GUARD_SIZE, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
  if (m != MAP_FAILED) {
    // An emulator may take advice it doesn't know for a hint and ignore it, so
    // see whether the page is really out of reach.
    guard_advice = madvise(m, GUARD_SIZE, MADV_GUARD_INSTALL) == 0 && access(m, F_OK) != 0 && errno == EFAULT;
    munmap(m, GUARD_SIZE);
  }
  if (!guard_advice) {
    long maps = os_max_maps();
    max_stacks = maps > 8192 ? (maps - 4096) / 2 : maps / 4;
  }
  const char *env = getenv("ALLOY_MAX_STACKS");
  if (env && atoll(env) > 0) max_stacks = atoll(env);
}

// ---- where a program that is being stopped waits ----

static rt_task *root;

// There are stack traces only on Linux, and the sanitizers know nothing of such a
// jump from stack to stack.
#if defined(__linux__) && !defined(RT_ASAN) && !defined(RT_TSAN)
#define MAX_TELL 16
static struct {
  rt_task *tasks[MAX_TELL];
  int n, next;
} waiting;

static void find_waiting(rt_task *t, int depth);

static void find_in_scope(rt_scope *s, int depth) {
  if (depth > 32) return;
  for (rt_task *t = s->tasks; t; t = t->snext) find_waiting(t, depth + 1);
  for (rt_scope *c = s->children; c; c = c->sib_next) {
    if (c->owner) find_waiting(c->owner, depth + 1);
    find_in_scope(c, depth + 1);
  }
}

static void find_waiting(rt_task *t, int depth) {
  for (int i = 0; i < waiting.n; i++)
    if (waiting.tasks[i] == t) return;
  if (waiting.n == MAX_TELL) return;
  if (t->state == T_PARKED && !atomic_load(&t->on_cpu)) waiting.tasks[waiting.n++] = t;
  for (rt_scope *s = t->cur_scope; s && s != t->scope; s = s->parent) find_in_scope(s, depth);
}

// tell_next runs on the stack of a waiting task, as if the call that switched away
// from it had called this instead. So it can print that stack, and goes on to the
// next.
static RT_COLD void tell_next(void) {
  if (waiting.next > 0) rt_print_trace_as("waiting:\n");
  if (waiting.next == waiting.n) _exit(2);
  rt_ctx_call(waiting.tasks[waiting.next++]->sp, tell_next);
}
#endif

// rt_print_waiting prints where the main task and those it started are waiting,
// as far as it can tell while others may go on, and ends the program. It is for a
// signal handler of a program that is stuck.
RT_COLD _Noreturn void rt_print_waiting(void) {
#ifdef MAX_TELL
  find_waiting(root, 0);
  tell_next();
#endif
  _exit(2);
}

int main(int argc, char **argv) {
  rt_set_args(argc, argv);
  rt_worker **p;
  RT_TLS_ADDR(rt_tls_worker, p);
  *p = &workers[0];
  workers[0].rng = (uint32_t)rt_now_ns() | 1;
#ifdef RT_TSAN
  workers[0].fiber = __tsan_get_current_fiber();
#endif
  install_altstack();
  struct sigaction sa = {.sa_sigaction = on_segv, .sa_flags = SA_SIGINFO | SA_ONSTACK};
#ifdef RT_ASAN
  sigaction(SIGSEGV, &sa, &asan_segv);
#else
  sigaction(SIGSEGV, &sa, NULL);
#endif
#ifdef __APPLE__
  sigaction(SIGBUS, &sa, NULL);  // what a guard page gives there
#endif
  init_limits();
  const char *seed = getenv("ALLOY_SCHED_SEED");
  if (seed && *seed) {
    rt_sched_seed(strtoull(seed, NULL, 10));
    rt_seeded = true;
    rt_mt = true;  // the locking paths, with no other thread
  }

  root = task_alloc(root_entry, 0, 0, NULL);
  root->stack = stack_map(ROOT_STACK_SIZE);
  if (!root->stack) rt_fatal("out of memory: cannot allocate the main stack");
  ctx_init(root);
  ring_push(&workers[0], root);
  schedule(&workers[0]);
}
