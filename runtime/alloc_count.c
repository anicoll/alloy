// Allocation counting for test builds. Codegen calls the _loc wrappers, so
// only allocations Alloy code makes count; runtime-internal ones (task
// records, channel buffers, stacks) go through rt_alloc directly and never
// count. Without RT_COUNT_ALLOC the wrappers forward and the counters read
// -1, which is how the code says counting is off.
#include "rt_internal.h"

#ifdef RT_COUNT_ALLOC

// One per thread, so that counting allocations writes nothing that threads
// share: a locked instruction on one total made four tasks 30 times slower, and
// benchmarks time what is counted. Only its thread writes n and bytes, so they
// need no read-modify-write. A reset remembers where they stood instead of
// zeroing them, which the owner's next store could undo.
typedef struct rt_ct {
  _Atomic uint64_t n, bytes;
  uint64_t base_n, base_bytes;  // under ct_reg_lock
  struct rt_ct *next;           // under ct_reg_lock
  bool registered;              // this thread only
} rt_ct;
RT_TLS RT_HIDDEN rt_ct rt_ct_tls;
RT_TLS_ACCESSOR(rt_ct, rt_ct_tls)

static inline rt_ct *ct_tls(void) {
  rt_ct *p;
  RT_TLS_ADDR(rt_ct_tls, p);
  return p;
}

static _Atomic int64_t ct_limit = -1;  // -1: no budget
static _Atomic bool ct_counting;
static _Atomic uint64_t ct_total;  // all threads, kept only for a budget

static rt_spin ct_reg_lock;
static rt_ct *ct_reg;  // under ct_reg_lock; the runtime's threads never exit

static rt_spin ct_over_lock;
static bool ct_over_set;  // under ct_over_lock
static const char *ct_over_file;
static int64_t ct_over_len, ct_over_line, ct_over_col;

// First site past the limit wins, checked against the all-thread total. A site
// in std says nothing to whoever wrote the test, so there the place is the
// line that called into std, where the trace knows it: line is then 0, and
// file holds file:line.
static void ct_record_over(const char *file, int64_t len, int32_t line, int32_t col) {
  rt_spin_lock(&ct_over_lock);
  if (!ct_over_set) {
    ct_over_set = true;
    ct_over_file = file;
    ct_over_len = len;
    ct_over_line = line;
    ct_over_col = col;
    if (len >= 4 && memcmp(file, "std/", 4) == 0) {
      static char place[1024];  // under ct_over_lock
      size_t n = rt_trace_user_place(place, sizeof place);
      if (n > 0) {
        ct_over_file = place;
        ct_over_len = (int64_t)n;
        ct_over_line = ct_over_col = 0;
      }
    }
  }
  rt_spin_unlock(&ct_over_lock);
}

static RT_NOINLINE void ct_register(rt_ct *t) {
  t->registered = true;
  rt_spin_lock(&ct_reg_lock);
  t->next = ct_reg;
  ct_reg = t;
  rt_spin_unlock(&ct_reg_lock);
}

static inline void ct_add(_Atomic uint64_t *c, uint64_t d) {
  atomic_store_explicit(c, atomic_load_explicit(c, memory_order_relaxed) + d, memory_order_relaxed);
}

// Size 0 gives a dummy block and does not count.
static void ct_count(int64_t size, const char *file, int64_t len, int32_t line, int32_t col) {
  rt_ct *t = ct_tls();
  if (RT_UNLIKELY(!t->registered)) ct_register(t);
  ct_add(&t->n, 1);
  ct_add(&t->bytes, (uint64_t)size);
  int64_t limit = atomic_load_explicit(&ct_limit, memory_order_relaxed);
  if (RT_UNLIKELY(limit >= 0)) {
    uint64_t total = atomic_fetch_add_explicit(&ct_total, 1, memory_order_relaxed) + 1;
    if ((int64_t)total > limit) ct_record_over(file, len, line, col);
  }
}

static void ct_zero(void) {
  rt_spin_lock(&ct_reg_lock);
  for (rt_ct *t = ct_reg; t; t = t->next) {
    t->base_n = atomic_load_explicit(&t->n, memory_order_relaxed);
    t->base_bytes = atomic_load_explicit(&t->bytes, memory_order_relaxed);
  }
  rt_spin_unlock(&ct_reg_lock);
  atomic_store_explicit(&ct_total, 0, memory_order_relaxed);
  rt_spin_lock(&ct_over_lock);
  ct_over_set = false;
  ct_over_file = NULL;
  ct_over_len = ct_over_line = ct_over_col = 0;
  rt_spin_unlock(&ct_over_lock);
}

void rt_count_reset(int64_t limit) {
  ct_zero();
  atomic_store_explicit(&ct_limit, limit, memory_order_seq_cst);
  atomic_store_explicit(&ct_counting, true, memory_order_seq_cst);
}

// Zeroes without touching counting, for ResetTimer while the timer is stopped.
void rt_count_zero(void) {
  ct_zero();
  atomic_store_explicit(&ct_limit, -1, memory_order_seq_cst);
}

void rt_count_on(void) { atomic_store_explicit(&ct_counting, true, memory_order_seq_cst); }
void rt_count_off(void) { atomic_store_explicit(&ct_counting, false, memory_order_seq_cst); }

void rt_count_get(int64_t *n, int64_t *bytes) {
  uint64_t tn = 0, tb = 0;
  rt_spin_lock(&ct_reg_lock);
  for (rt_ct *t = ct_reg; t; t = t->next) {
    tn += atomic_load_explicit(&t->n, memory_order_relaxed) - t->base_n;
    tb += atomic_load_explicit(&t->bytes, memory_order_relaxed) - t->base_bytes;
  }
  rt_spin_unlock(&ct_reg_lock);
  *n = (int64_t)tn;
  *bytes = (int64_t)tb;
}

void rt_count_over(const char **file, int64_t *file_len, int64_t *line, int64_t *col) {
  rt_spin_lock(&ct_over_lock);
  if (ct_over_set) {
    *file = ct_over_file;
    *file_len = ct_over_len;
    *line = ct_over_line;
    *col = ct_over_col;
  } else {
    *file = NULL;
    *file_len = *line = *col = 0;
  }
  rt_spin_unlock(&ct_over_lock);
}

void *rt_alloc_loc(int64_t size, const char *file, int64_t file_len, int32_t line, int32_t col) {
  if (size > 0 && atomic_load_explicit(&ct_counting, memory_order_relaxed))
    ct_count(size, file, file_len, line, col);
  return rt_alloc(size);
}

void *rt_alloc_zeroed_loc(int64_t size, const char *file, int64_t file_len, int32_t line, int32_t col) {
  if (size > 0 && atomic_load_explicit(&ct_counting, memory_order_relaxed))
    ct_count(size, file, file_len, line, col);
  return rt_alloc_zeroed(size);
}

// A grow counts one allocation of the new size, moved or not: what a list
// append costs must not depend on the allocator (under AddressSanitizer a
// realloc always moves).
void *rt_realloc_loc(void *p, int64_t old_size, int64_t new_size, const char *file, int64_t file_len, int32_t line, int32_t col) {
  if (new_size > old_size && atomic_load_explicit(&ct_counting, memory_order_relaxed))
    ct_count(new_size, file, file_len, line, col);
  return rt_realloc(p, old_size, new_size);
}

#else

void *rt_alloc_loc(int64_t size, const char *file, int64_t file_len, int32_t line, int32_t col) {
  (void)file; (void)file_len; (void)line; (void)col;
  return rt_alloc(size);
}

void *rt_alloc_zeroed_loc(int64_t size, const char *file, int64_t file_len, int32_t line, int32_t col) {
  (void)file; (void)file_len; (void)line; (void)col;
  return rt_alloc_zeroed(size);
}

void *rt_realloc_loc(void *p, int64_t old_size, int64_t new_size, const char *file, int64_t file_len, int32_t line, int32_t col) {
  (void)file; (void)file_len; (void)line; (void)col;
  return rt_realloc(p, old_size, new_size);
}

void rt_count_reset(int64_t limit) { (void)limit; }
void rt_count_zero(void) {}
void rt_count_on(void) {}
void rt_count_off(void) {}

void rt_count_get(int64_t *n, int64_t *bytes) {
  *n = -1;
  *bytes = -1;
}

void rt_count_over(const char **file, int64_t *file_len, int64_t *line, int64_t *col) {
  *file = NULL;
  *file_len = *line = *col = 0;
}

#endif
