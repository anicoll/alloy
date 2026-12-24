// Size-class allocator with per-thread free lists and sized free.
// Small blocks (<= 32 KiB) come from thread-local lists, refilled from a global
// pool of batches or bumped from chunks. A block freed by another thread just
// joins that thread's list; long lists hand a batch back to the global pool.
// Small memory is never returned to the OS. Large blocks go to malloc, whose
// realloc uses mremap.
#include "rt_internal.h"
#ifdef RT_ASAN
#include "alloc_asan.h"
#else
#include <stdlib.h>
#include <sys/mman.h>

#define SMALL_MAX 32768
#define NCLASS 40  // 8 classes of 16 up to 128, then 4 per power of two
#define CHUNK (256 * 1024)

typedef struct block {
  struct block *next;
  struct block *next_batch;  // used only by the first block of a global batch
} block;

struct rt_bin {
  block *head;
  uint32_t count, max;  // max 0 until the first refill or flush
};
struct rt_tcache {
  struct rt_bin bin[NCLASS];
  char *bump, *end;
};
RT_TLS RT_HIDDEN struct rt_tcache rt_tc;

static struct {
  rt_spin lock;
  block *batches;
} pool[NCLASS];

static _Alignas(16) char zero_block[16];

// Branch-free: below 128 the classes are 16 apart, then 4 per power of two.
static inline unsigned size_class(uint64_t n) {  // 1 <= n <= SMALL_MAX
  unsigned lg = 63 - (unsigned)__builtin_clzll((n - 1) | 64);
  return (lg - 6) * 4 + (unsigned)((n - 1) >> (lg - 2));
}
static inline uint32_t class_size(unsigned c) {
  if (c < 8) return (c + 1) * 16;
  unsigned lg = 7 + (c - 8) / 4;
  return (1u << lg) + ((c - 8) % 4 + 1) * (1u << (lg - 2));
}
static inline uint32_t batch_len(unsigned c) {
  uint32_t n = 16384 / class_size(c);
  return n < 2 ? 2 : n > 64 ? 64 : n;
}

static inline struct rt_tcache *tcache(void) {
  struct rt_tcache *tc;
  RT_TLS_ADDR(rt_tc, tc);
  return tc;
}

static RT_COLD void oom(void) { rt_panic_msg("out of memory"); }

static void *large_alloc(int64_t size, bool zero) {
  if (RT_UNLIKELY(size < 0)) oom();
  void *p = zero ? calloc(1, (size_t)size) : malloc((size_t)size);
  if (RT_UNLIKELY(!p)) oom();
  return p;
}

static RT_NOINLINE void *refill(unsigned c) {
  struct rt_tcache *tc = tcache();
  struct rt_bin *b = &tc->bin[c];
  uint32_t n = batch_len(c), size = class_size(c);
  b->max = 2 * n;

  rt_spin_lock(&pool[c].lock);
  block *h = pool[c].batches;
  if (h) pool[c].batches = h->next_batch;
  rt_spin_unlock(&pool[c].lock);
  if (h) {
    b->head = h->next;
    b->count = n - 1;
    return h;
  }

  if ((size_t)(tc->end - tc->bump) < size) {
    char *m = mmap(NULL, CHUNK, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    if (m == MAP_FAILED) oom();
    tc->bump = m;  // the old tail is at most one block and is abandoned
    tc->end = m + CHUNK;
  }
  uint32_t fit = (uint32_t)((size_t)(tc->end - tc->bump) / size);
  if (fit > n) fit = n;
  char *first = tc->bump;
  tc->bump += (size_t)fit * size;
  // Thread blocks 1..fit-1 in address order.
  block *head = b->head;
  for (uint32_t i = fit - 1; i >= 1; i--) {
    block *x = (block *)(first + (size_t)i * size);
    x->next = head;
    head = x;
  }
  b->head = head;
  b->count += fit - 1;
  return first;
}

// The list got long: keep the newest batch, give the next one to the pool.
static RT_NOINLINE void flush(unsigned c) {
  struct rt_bin *b = &tcache()->bin[c];
  uint32_t n = batch_len(c);
  if (b->max == 0) {  // first free on a thread that never allocated this class
    b->max = 2 * n;
    if (b->count <= b->max) return;
  }
  block *keep = b->head;
  for (uint32_t i = 1; i < n; i++) keep = keep->next;
  block *first = keep->next, *last = first;
  for (uint32_t i = 1; i < n; i++) last = last->next;
  keep->next = last->next;
  last->next = NULL;
  b->count -= n;
  rt_spin_lock(&pool[c].lock);
  first->next_batch = pool[c].batches;
  pool[c].batches = first;
  rt_spin_unlock(&pool[c].lock);
}

static inline void *small_alloc(unsigned c) {
  struct rt_bin *b = &tcache()->bin[c];
  block *p = b->head;
  if (RT_LIKELY(p != NULL)) {
    b->head = p->next;
    b->count--;
    return p;
  }
  return refill(c);
}

static inline void small_free(void *p, unsigned c) {
  // The compiler tells LLVM that number storage and header storage never
  // overlap (codegen/alias.go). That is true of blocks, not of addresses: keep
  // every access to the old block before any to its successor.
  __asm__ volatile("" : : : "memory");
  struct rt_bin *b = &tcache()->bin[c];
  block *x = p;
  x->next = b->head;
  b->head = x;
  if (RT_UNLIKELY(++b->count > b->max)) flush(c);
}

__attribute__((always_inline)) inline void *rt_alloc(int64_t size) {
  if (RT_LIKELY((uint64_t)(size - 1) < SMALL_MAX)) return small_alloc(size_class((uint64_t)size));
  if (size == 0) return zero_block;
  return large_alloc(size, false);
}

__attribute__((always_inline)) inline void *rt_alloc_zeroed(int64_t size) {
  if (RT_LIKELY((uint64_t)(size - 1) < SMALL_MAX)) {
    void *p = small_alloc(size_class((uint64_t)size));
    // Blocks are at least size rounded up to 16.
    return __builtin_memset(p, 0, (size_t)size);
  }
  if (size == 0) return zero_block;
  return large_alloc(size, true);
}

__attribute__((always_inline)) inline void rt_free(void *p, int64_t size) {
  if (RT_LIKELY((uint64_t)(size - 1) < SMALL_MAX)) {
    small_free(p, size_class((uint64_t)size));
    return;
  }
  if (size != 0) free(p);
}

void *rt_realloc(void *p, int64_t old_size, int64_t new_size) {
  bool old_small = (uint64_t)(old_size - 1) < SMALL_MAX;
  bool new_small = (uint64_t)(new_size - 1) < SMALL_MAX;
  if (old_small && new_small && size_class((uint64_t)old_size) == size_class((uint64_t)new_size))
    return p;
  if (old_size > SMALL_MAX && new_size > SMALL_MAX) {
    void *q = realloc(p, (size_t)new_size);
    if (!q) oom();
    return q;
  }
  void *q = rt_alloc(new_size);
  int64_t n = old_size < new_size ? old_size : new_size;
  if (n > 0) memcpy(q, p, (size_t)n);
  rt_free(p, old_size);
  return q;
}
#endif  // !RT_ASAN
