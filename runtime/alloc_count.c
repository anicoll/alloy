// Allocation counting for test builds. Codegen calls the _loc wrappers, so
// only allocations Alloy code makes count; runtime-internal ones (task
// records, channel buffers, stacks) go through rt_alloc directly and never
// count. Without RT_COUNT_ALLOC the wrappers forward and the counters read
// -1, which is how the code says counting is off.
#include "rt_internal.h"

#ifdef RT_COUNT_ALLOC

typedef struct {
  _Atomic uint64_t n, bytes;
  bool registered;  // this thread only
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
static _Atomic uint64_t ct_total;  // all threads, for the budget check

enum { CT_MAX_THREADS = 256 };
static rt_spin ct_reg_lock;
static rt_ct *ct_reg[CT_MAX_THREADS];
static int ct_reg_n;  // under ct_reg_lock

static rt_spin ct_over_lock;
static bool ct_over_set;  // under ct_over_lock
static const char *ct_over_file;
static int64_t ct_over_len, ct_over_line, ct_over_col;

// First site past the limit wins, checked against the all-thread total.
static void ct_record_over(const char *file, int64_t len, int32_t line, int32_t col) {
  rt_spin_lock(&ct_over_lock);
  if (!ct_over_set) {
    ct_over_set = true;
    ct_over_file = file;
    ct_over_len = len;
    ct_over_line = line;
    ct_over_col = col;
  }
  rt_spin_unlock(&ct_over_lock);
}

static rt_ct *ct_ensure(void) {
  rt_ct *t = ct_tls();
  if (RT_LIKELY(t->registered)) return t;
  t->registered = true;
  rt_spin_lock(&ct_reg_lock);
  if (ct_reg_n < CT_MAX_THREADS) ct_reg[ct_reg_n++] = t;
  rt_spin_unlock(&ct_reg_lock);
  return t;
}

// Size 0 gives a dummy block and does not count.
static void ct_count(int64_t size, const char *file, int64_t len, int32_t line, int32_t col) {
  rt_ct *t = ct_ensure();
  atomic_fetch_add_explicit(&t->n, 1, memory_order_relaxed);
  atomic_fetch_add_explicit(&t->bytes, (uint64_t)size, memory_order_relaxed);
  uint64_t total = atomic_fetch_add_explicit(&ct_total, 1, memory_order_relaxed) + 1;
  int64_t limit = atomic_load_explicit(&ct_limit, memory_order_relaxed);
  if (limit >= 0 && (int64_t)total > limit) ct_record_over(file, len, line, col);
}

static void ct_zero(void) {
  ct_ensure();
  rt_spin_lock(&ct_reg_lock);
  for (int i = 0; i < ct_reg_n; i++) {
    atomic_store_explicit(&ct_reg[i]->n, 0, memory_order_relaxed);
    atomic_store_explicit(&ct_reg[i]->bytes, 0, memory_order_relaxed);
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
  for (int i = 0; i < ct_reg_n; i++) {
    tn += atomic_load_explicit(&ct_reg[i]->n, memory_order_relaxed);
    tb += atomic_load_explicit(&ct_reg[i]->bytes, memory_order_relaxed);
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
