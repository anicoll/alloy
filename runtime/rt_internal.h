// Private to the runtime. Compiled user programs never see this.
#ifndef ALLOY_RT_INTERNAL_H
#define ALLOY_RT_INTERNAL_H
#ifndef _GNU_SOURCE
#define _GNU_SOURCE
#endif
#include <sched.h>
#include <stdatomic.h>
#include <string.h>
#include "alloy_rt.h"

#if defined(__SANITIZE_ADDRESS__)
#define RT_ASAN 1
#elif defined(__has_feature)
#if __has_feature(address_sanitizer)
#define RT_ASAN 1
#endif
#endif

#define RT_LIKELY(x) __builtin_expect(!!(x), 1)
#define RT_UNLIKELY(x) __builtin_expect(!!(x), 0)
#define RT_NOINLINE __attribute__((noinline))
#define RT_COLD __attribute__((noinline, cold))
#define RT_HIDDEN __attribute__((visibility("hidden")))

#if !defined(__x86_64__) && !defined(__aarch64__)
#error "alloy runtime: unsupported architecture"
#endif

// A task can resume on another thread, and LTO inlines this code into functions
// that switch. The compiler treats a thread-local's address as a constant within
// a function, so it must never compute one itself: volatile asm is re-run at
// every use and can't be hoisted across a switch.
#if defined(__x86_64__)
#define RT_TLS_ADDR(sym, out) \
  __asm__ volatile("movq %%fs:0, %0\n\tleaq " #sym "@tpoff(%0), %0" : "=r"(out))
#else
#define RT_TLS_ADDR(sym, out)                                      \
  __asm__ volatile("mrs %0, tpidr_el0\n\tadd %0, %0, #:tprel_hi12:" #sym ", lsl #12" \
                   "\n\tadd %0, %0, #:tprel_lo12_nc:" #sym : "=r"(out))
#endif
#if defined(__APPLE__)
// A thread-local is found by calling the loader. The function for each does
// that, noinline and with an answer the compiler can't know.
#undef RT_TLS_ADDR
#define RT_TLS_ADDR(sym, out) ((out) = rt_tls_addr_##sym())
#define RT_TLS __thread
#define RT_TLS_ACCESSOR(type, sym)                 \
  static RT_NOINLINE type *rt_tls_addr_##sym(void) { \
    type *p = &sym;                                \
    __asm__ volatile("" : "+r"(p) : : "memory");    \
    return p;                                      \
  }
#else
#define RT_TLS __thread __attribute__((used, tls_model("local-exec")))
#define RT_TLS_ACCESSOR(type, sym)  // after each RT_TLS; macOS needs it
#endif

static inline void rt_relax(void) {
#if defined(__x86_64__)
  __builtin_ia32_pause();
#else
  __asm__ volatile("yield");
#endif
}

// Spinlock for short critical sections. A holder never parks.
typedef _Atomic uint32_t rt_spin;

static RT_NOINLINE __attribute__((unused)) void rt_spin_slow(rt_spin *l) {
  for (unsigned i = 0;; i++) {
    if (!atomic_load_explicit(l, memory_order_relaxed) &&
        !atomic_exchange_explicit(l, 1, memory_order_acquire))
      return;
    if (i < 100) rt_relax();
    else sched_yield();
  }
}
static inline void rt_spin_lock(rt_spin *l) {
  if (RT_UNLIKELY(atomic_exchange_explicit(l, 1, memory_order_acquire))) rt_spin_slow(l);
}
static inline void rt_spin_unlock(rt_spin *l) { atomic_store_explicit(l, 0, memory_order_release); }

#include "os.h"

// Set while a test runs, and called after each use of a file: 'R' reads it or looks
// whether it's there, 'l' the same but doesn't follow a link, 'W' writes it, 'X'
// makes, moves or removes the name, 'D' lists the directory. 'P' comes with a port
// to listen on. A change that failed only tells what is there. See testrun.c.
extern void (*rt_note)(char how, const char *what);
#define NOTE(how, what, ok)                                                    \
  do {                                                                         \
    char how_ = (how);                                                         \
    if (RT_UNLIKELY(rt_note != NULL))                                          \
      rt_note((ok) ? how_ : how_ == 'W' ? 'R' : how_ == 'X' ? 'l' : how_, what); \
  } while (0)

// True once worker threads exist. Set before the first one is created.
extern RT_HIDDEN bool rt_mt;

// Unmaps the surplus stacks in batches (stack_unmap.c). The empty case is
// the common one: one atomic load and no lock. The pool is passed by
// pointer so the function can live outside sched.c.
__attribute__((noinline)) void unmap_surplus(rt_spin *lock, uint8_t **head,
                                              _Atomic int *n, _Atomic int64_t *live,
                                              size_t one);

// Unmaps a surplus stack list detached from the surplus pool (stack_unmap.c).
// Each entry is a stack top as returned by stack_get; `one` is a stack plus
// its guard. Successful unmaps are subtracted from *live. Runs whose munmap
// fails are returned linked through the same top-8 link, in *failed.
void unmap_stack_list(uint8_t *list, int n, size_t one, _Atomic int64_t *live,
                      uint8_t **failed, int *nfailed);

// Panic with a runtime-made message and no source position.
_Noreturn void rt_panic_msg(const char *msg);
// The same, but the program always ends: for what is no fault of one call.
_Noreturn void rt_fatal(const char *msg);
// Panics in a guarded call (see sched.c).
extern RT_HIDDEN _Atomic bool rt_guards;  // there has been one
#define RT_GUARDS() atomic_load_explicit(&rt_guards, memory_order_relaxed)
RT_HIDDEN bool rt_panic_guarded(bool *first);
RT_HIDDEN _Noreturn void rt_panic_unwind(void);
// Best-effort flush for the panic paths: never blocks.
void rt_out_flush_panic(bool goes_on);
void rt_mutex_release(void *m);  // unlock that is no scheduling point
void rt_out_flush_waiting(void);
size_t rt_trace_place(char *s, size_t cap);
size_t rt_trace_user_place(char *s, size_t cap);
void rt_print_trace(void);
void rt_print_trace_as(const char *title);
_Noreturn void rt_print_waiting(void);
// Around a system call that may block the thread: the monitor gets another
// thread to run what waits meanwhile. before_block also hands off at once.
void rt_before_block(void);
void rt_after_block(void);
// Signals: catch those in the mask, and take one that has arrived (or 0).
RT_HIDDEN void rt_signal_watch(uint64_t mask);
RT_HIDDEN int64_t rt_signal_take(uint64_t mask);
// Set once a pipe to a child exists: writing to one must not raise SIGPIPE.
extern RT_HIDDEN _Atomic bool rt_child_pipes;
void rt_block_enter(void);  // the same, leaving the handover to the monitor
void rt_block_exit(void);

// A seeded run may switch tasks here. Never call it holding a spinlock.
extern RT_HIDDEN bool rt_seeded_on;
void rt_sched_point_slow(void);
void rt_sched_seed(uint64_t seed);
bool rt_sched_chose(void);
static inline void rt_sched_point(void) {
  if (RT_UNLIKELY(rt_seeded_on)) rt_sched_point_slow();
}
void rt_set_args(int argc, char **argv);

// ---- between sched.c and chan.c ----
enum { RT_RUNNING = 0, RT_WAIT_CANCEL, RT_WAIT_PLAIN, RT_CLAIMED, RT_CANCELLED };

typedef struct rt_task rt_task;
// A lock that is held, for a panic to deal with.
typedef struct rt_held {
  struct rt_held *next, **prev;  // prev is NULL while not listed
  void *lock;
  int64_t kind;
} rt_held;
enum { HELD_MUTEX, HELD_READ, HELD_WRITE, HELD_PERMIT };
RT_HIDDEN void rt_held_add(rt_held *n, void *lock, int64_t kind);
RT_HIDDEN void rt_held_drop(rt_held *n);
rt_task *rt_current(void);
_Atomic uint32_t *rt_wake_word(rt_task *t);
void rt_park(rt_task *t);             // switch away until rt_ready(t)
void rt_ready(rt_task *t);            // only by whoever claimed the wake word
bool rt_task_cancelled(rt_task *t);
void rt_set_fired(rt_task *t, void *w);
void *rt_get_fired(rt_task *t);
uint32_t rt_rand(void);

// Deadlines and timers.
int64_t rt_timer_clock(void);
int64_t rt_deadline(int64_t ns);
void rt_timer_arm(rt_task *t, int64_t deadline);
void rt_timer_disarm(rt_task *t);
bool rt_sleep_until(int64_t deadline);

// Makes t visible to cancels from above; cheap after the first time.
void rt_task_link_once(rt_task *t);

// Publish "parked, may be cancelled". Returns false if already cancelled, in
// which case the caller must not park (and nobody will ready it).
static inline bool rt_prepare_cancellable(rt_task *t) {
  rt_task_link_once(t);
  atomic_store_explicit(rt_wake_word(t), RT_WAIT_CANCEL, memory_order_seq_cst);
  if (RT_LIKELY(!rt_task_cancelled(t))) return true;
  uint32_t e = RT_WAIT_CANCEL;
  return !atomic_compare_exchange_strong(rt_wake_word(t), &e, RT_RUNNING);
}
static inline bool rt_claim(rt_task *t) {
  uint32_t e = RT_WAIT_CANCEL;
  return atomic_compare_exchange_strong_explicit(rt_wake_word(t), &e, RT_CLAIMED,
                                                 memory_order_acq_rel, memory_order_relaxed);
}
#endif
