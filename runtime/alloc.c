// Size-class allocator with per-thread free lists and sized free.
// Small blocks (<= 32 KiB) come from thread-local lists, refilled from a global
// pool of batches or cut from a span, 64 KiB that hold blocks of one class. A
// block freed by another thread just joins that thread's list; long lists hand a
// batch back to the global pool. When the pools hold much and yet a new span is
// needed, spans whose blocks are all in the pools are taken back and serve any
// class (reclaim). Small memory is never returned to the OS. Large blocks have
// size classes of their own, so freed ones are reused by size instead of being
// left in the system malloc zone, where macOS keeps them resident.
#include "rt_internal.h"
#ifdef RT_ASAN
#include "alloc_asan.h"
#else
#include <stdlib.h>
#include <sys/mman.h>

#define SMALL_MAX 32768
#define NCLASS 60  // 8 classes of 16 up to 128, then 4 per power of two, from 1 KiB on 8
#define SPAN ((size_t)64 * 1024)
#define REGION ((size_t)4 * 1024 * 1024)  // and aligned to it
#define SPANS (REGION / SPAN)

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
  struct { char *next, *end; } cut[NCLASS];  // the part of a span not yet cut
};
RT_TLS RT_HIDDEN struct rt_tcache rt_tc;
RT_TLS_ACCESSOR(struct rt_tcache, rt_tc)

static struct {
  rt_spin lock;
  _Atomic uint32_t count;  // of batches; written under the lock
  block *batches;
} pool[NCLASS];

// Memory is mapped in regions. The first span of a region holds the headers of
// all, so that two blocks of 32 KiB fit in one. Only reclaim and the list of
// free spans use the headers.
typedef struct span {
  struct span *next;
  uint32_t blocks, seen;  // how many it holds; how many reclaim has found free
} span;
_Static_assert(SPANS * sizeof(span) <= SPAN, "headers fit");

static _Alignas(16) char zero_block[16];

// Up to 128 the classes are 16 apart, then 4 per power of two, and 8 from 1 KiB
// on, where a quarter lost is worth more than a few half-used spans. A table finds
// them in fewer steps than arithmetic. Most sizes are below 1 KiB, and for those
// it takes one cache line. For a constant size nothing is left of it.
#define C4(c, k) /* the 4 classes from c that share out (64 k, 128 k] bytes */ \
  [4 * k + 1 ... 5 * k] = c, [5 * k + 1 ... 6 * k] = c + 1, [6 * k + 1 ... 7 * k] = c + 2, [7 * k + 1 ... 8 * k] = c + 3
#define C8(c, k) /* 8 classes for the same */ \
  [8 * k + 1 ... 9 * k] = c, [9 * k + 1 ... 10 * k] = c + 1, [10 * k + 1 ... 11 * k] = c + 2, [11 * k + 1 ... 12 * k] = c + 3, \
  [12 * k + 1 ... 13 * k] = c + 4, [13 * k + 1 ... 14 * k] = c + 5, [14 * k + 1 ... 15 * k] = c + 6, [15 * k + 1 ... 16 * k] = c + 7
static const _Alignas(64) uint8_t class_of[SMALL_MAX / 16 + 1] = {
    [1] = 0, 1, 2, 3, 4, 5, 6, 7,
    C4(8, 2), C4(12, 4), C4(16, 8), C8(20, 8), C8(28, 16), C8(36, 32), C8(44, 64), C8(52, 128)};
#undef C4
#undef C8
static inline unsigned size_class(uint64_t n) {  // 1 <= n <= SMALL_MAX
  return class_of[(n + 15) / 16];
}
static inline uint32_t class_size(unsigned c) {
  if (c < 8) return (c + 1) * 16;
  if (c >= 20) return (9 + (c - 20) % 8) << (7 + (c - 20) / 8);
  unsigned lg = 7 + (c - 8) / 4;
  return (1u << lg) + ((c - 8) % 4 + 1) * (1u << (lg - 2));
}
static inline uint32_t batch_len(unsigned c) {
  uint32_t n = 16384 / class_size(c);
  return n < 2 ? 2 : n > 256 ? 256 : n;
}

static inline struct rt_tcache *tcache(void) {
  struct rt_tcache *tc;
  RT_TLS_ADDR(rt_tc, tc);
  return tc;
}

static RT_COLD void oom(void) { rt_fatal("out of memory"); }

// glibc gives free memory at the end of its heap back to the system once it is
// 128 KiB, so a loop that makes and drops two lists of 80 KB paid for two system
// calls and fresh pages every round. It raises that limit to twice the largest
// block it has seen mapped and freed, and maps only larger ones from then on.
// Showing it one block of 256 KiB does that without fixing the limits, which
// mallopt would. Another malloc doesn't mind.
static RT_COLD void raise_limits(void) {
  void *volatile p = malloc((size_t)1 << 18);  // volatile: or the pair is optimised away
  free(p);
}

// Large blocks have classes a quarter apart, starting just above
// SMALL_MAX. A freed block is found again by the size it was taken with:
// rt_free knows that size, so no header is needed. Freed blocks wait in
// a locked pool per class; fresh ones are mmap'ed. Sizes past the last
// class go to malloc as before.
#define LARGE_MAX 96  // 41 KiB by 5/4, to about 60 TiB
static uint64_t large_class_size(unsigned k) {
  uint64_t s = SMALL_MAX;
  for (unsigned i = 0; i <= k; i++) s = (s * 5 + 3) / 4;  // ceil(s * 5/4)
  return (s + 15) & ~(uint64_t)15;
}
static bool large_class(uint64_t size, unsigned *k) {  // SMALL_MAX < size
  for (unsigned i = 0; i < LARGE_MAX; i++)
    if (large_class_size(i) >= size) {
      *k = i;
      return true;
    }
  return false;
}

// One locked pool per class, no per-thread lists: a large block is not
// hot enough to justify one, and per-thread lists would keep a copy of
// every class in every thread. The pool keeps only a few blocks, so a
// class the program has finished with is unmapped rather than kept.
static struct {
  rt_spin lock;
  block *head;
  uint32_t count;
} lpool[LARGE_MAX];

// Only for sizes past the last class.
static void *malloc_large(int64_t size, bool zero) {
  static _Atomic bool raised;
  if (RT_UNLIKELY(!atomic_load_explicit(&raised, memory_order_relaxed))) {
    atomic_store_explicit(&raised, true, memory_order_relaxed);
    raise_limits();
  }
  void *p = zero ? calloc(1, (size_t)size) : malloc((size_t)size);
  if (RT_UNLIKELY(!p)) oom();
  return p;
}

static void *large_alloc(int64_t size, bool zero) {
  if (RT_UNLIKELY(size < 0)) oom();
  unsigned k;
  if (!large_class((uint64_t)size, &k)) return malloc_large(size, zero);
  rt_spin_lock(&lpool[k].lock);
  block *p = lpool[k].head;
  if (p) {
    lpool[k].head = p->next;
    lpool[k].count--;
  }
  rt_spin_unlock(&lpool[k].lock);
  if (!p) {
    p = mmap(NULL, (size_t)large_class_size(k), PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    if (p == MAP_FAILED) oom();
  }
  if (zero) memset(p, 0, (size_t)size);
  return p;
}

static void large_free(void *p, int64_t size) {
  unsigned k;
  if (!large_class((uint64_t)size, &k)) {
    free(p);
    return;
  }
  // As in small_free: keep every access to the old block before any to its successor.
  __asm__ volatile("" : : : "memory");
  rt_spin_lock(&lpool[k].lock);
  block *x = p;
  if (lpool[k].count < 2) {
    x->next = lpool[k].head;
    lpool[k].head = x;
    lpool[k].count++;
    rt_spin_unlock(&lpool[k].lock);
  } else {
    rt_spin_unlock(&lpool[k].lock);
    munmap(p, (size_t)large_class_size(k));
  }
}

static struct {
  rt_spin lock;
  span *free;
  char *next, *end;   // mapped and never used
  size_t mapped;      // bytes in all
  size_t used;        // bytes of the spans handed out so far
  size_t retry;       // no reclaim before mapped is this much
} spans;
static rt_spin reclaiming;

static inline span *span_of(void *p) {
  uintptr_t a = (uintptr_t)p, region = a & ~(uintptr_t)(REGION - 1);
  return (span *)region + (a - region) / SPAN;
}
static inline char *span_mem(span *s) {
  uintptr_t region = (uintptr_t)s & ~(uintptr_t)(REGION - 1);
  return (char *)region + (size_t)(s - (span *)region) * SPAN;
}

// Bytes in the pools, roughly: others may be changing them.
static size_t pooled(void) {
  size_t n = 0;
  for (unsigned c = 0; c < NCLASS; c++)
    n += (size_t)atomic_load_explicit(&pool[c].count, memory_order_relaxed) * batch_len(c) * class_size(c);
  return n;
}

// reclaim takes back the spans of class c that consist of free blocks only.
// Every batch in the pool has exactly batch_len blocks and belongs to nobody, so
// once detached it can be read without a lock. A span's blocks in use, in a
// thread's list or not yet cut are never in the pool, so then its count stays
// short. Returns the number of spans.
static size_t reclaim_class(unsigned c) {
  rt_spin_lock(&pool[c].lock);
  block *all = pool[c].batches;
  pool[c].batches = NULL;
  atomic_store_explicit(&pool[c].count, 0, memory_order_relaxed);
  rt_spin_unlock(&pool[c].lock);
  if (!all) return 0;

  span *touched = NULL;
  for (block *b = all; b; b = b->next_batch)
    for (block *x = b; x; x = x->next) {
      span *s = span_of(x);
      if (s->seen++ == 0) {
        s->next = touched;
        touched = s;
      }
    }

  // The rest goes back in new batches. A last, shorter one can't: it goes to
  // this thread's list.
  uint32_t n = batch_len(c), have = 0, made = 0;
  block *head = NULL, *batches = NULL, *oldest = NULL;
  for (block *b = all, *nb; b; b = nb) {
    nb = b->next_batch;
    for (block *x = b, *nx; x; x = nx) {
      nx = x->next;
      span *s = span_of(x);
      if (s->seen == s->blocks) continue;
      x->next = head;
      head = x;
      if (++have == n) {
        head->next_batch = batches;
        if (!batches) oldest = head;
        batches = head;
        head = NULL;
        have = 0;
        made++;
      }
    }
  }
  struct rt_bin *bin = &tcache()->bin[c];
  while (head) {
    block *x = head;
    head = x->next;
    x->next = bin->head;
    bin->head = x;
    bin->count++;
  }
  if (batches) {
    rt_spin_lock(&pool[c].lock);
    oldest->next_batch = pool[c].batches;
    pool[c].batches = batches;
    atomic_store_explicit(&pool[c].count, atomic_load_explicit(&pool[c].count, memory_order_relaxed) + made,
                          memory_order_relaxed);
    rt_spin_unlock(&pool[c].lock);
  }

  size_t got = 0;
  span *first = NULL, *last = NULL;
  for (span *s = touched, *ns; s; s = ns) {
    ns = s->next;
    bool whole = s->seen == s->blocks;
    s->seen = 0;
    if (!whole) continue;
    s->next = first;
    first = s;
    if (!last) last = s;
    got++;
  }
  if (first) {
    rt_spin_lock(&spans.lock);
    last->next = spans.free;
    spans.free = first;
    rt_spin_unlock(&spans.lock);
  }
  return got;
}

static span *free_span(void) {
  span *s = spans.free;
  if (s) spans.free = s->next;
  return s;
}

static RT_NOINLINE span *new_span(void) {
  rt_spin_lock(&spans.lock);
  span *s = free_span();
  if (s) goto done;
  size_t used = spans.used;
  bool worth = used >= spans.retry;
  rt_spin_unlock(&spans.lock);

  // Before the program grows: is a quarter of its memory or more lying in the
  // pools? Looking costs a visit to each of those blocks. If it yields little,
  // the program must first grow by a quarter, so that the visits stay a small
  // part of the work that filled the memory.
  if (worth && used >= REGION && pooled() >= used / 4) {
    if (!atomic_exchange_explicit(&reclaiming, 1, memory_order_acquire)) {
      size_t got = 0;
      for (unsigned c = 0; c < NCLASS; c++) got += reclaim_class(c);
      rt_spin_lock(&spans.lock);
      spans.retry = got * SPAN >= spans.used / 8 ? 0 : spans.used + spans.used / 4;
      rt_spin_unlock(&spans.lock);
      rt_spin_unlock(&reclaiming);
    } else {
      // Another thread is at it. Growing meanwhile would defeat the purpose.
      while (atomic_load_explicit(&reclaiming, memory_order_relaxed)) {
        rt_spin_lock(&spans.lock);
        s = free_span();
        if (s) goto done;
        rt_spin_unlock(&spans.lock);
        sched_yield();
      }
    }
  }

  rt_spin_lock(&spans.lock);
  s = free_span();
  if (!s && spans.next == spans.end) {
    size_t size = spans.mapped / 4 & ~(REGION - 1);
    if (size < REGION) size = REGION;
    if (size > 16 * REGION) size = 16 * REGION;
    char *m = mmap(NULL, size + REGION, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS | MAP_NORESERVE, -1, 0);
    if (m == MAP_FAILED) {
      rt_spin_unlock(&spans.lock);
      oom();
    }
    char *at = (char *)(((uintptr_t)m + REGION - 1) & ~(uintptr_t)(REGION - 1));
    if (at != m) munmap(m, (size_t)(at - m));
    munmap(at + size, (size_t)(m + REGION - at));
    spans.next = at;
    spans.end = at + size;
    spans.mapped += size;
  }
done:
  if (!s) {
    if (((uintptr_t)spans.next & (REGION - 1)) == 0) spans.next += SPAN;  // the headers
    s = span_of(spans.next);
    spans.next += SPAN;
    spans.used += SPAN;
  }
  rt_spin_unlock(&spans.lock);
  return s;
}

static RT_NOINLINE void *refill(unsigned c) {
  struct rt_tcache *tc = tcache();
  struct rt_bin *b = &tc->bin[c];
  uint32_t n = batch_len(c), size = class_size(c);
  b->max = 2 * n;

  rt_spin_lock(&pool[c].lock);
  block *h = pool[c].batches;
  if (h) {
    pool[c].batches = h->next_batch;
    atomic_store_explicit(&pool[c].count, atomic_load_explicit(&pool[c].count, memory_order_relaxed) - 1,
                          memory_order_relaxed);
  }
  rt_spin_unlock(&pool[c].lock);
  if (h) {
    b->head = h->next;
    b->count = n - 1;
    return h;
  }

  if (tc->cut[c].next == tc->cut[c].end) {
    span *s = new_span();
    // Spans begin at the same place in the cache: start each class elsewhere.
    size_t skip = size <= 4096 ? 128 * (c % 32) : 0;
    char *from = span_mem(s) + skip;
    s->next = NULL;
    s->seen = 0;
    s->blocks = (uint32_t)((SPAN - skip) / size);
    tc->cut[c].next = from;
    tc->cut[c].end = from + (size_t)s->blocks * size;
  }
  uint32_t fit = (uint32_t)((size_t)(tc->cut[c].end - tc->cut[c].next) / size);
  if (fit > n) fit = n;
  char *first = tc->cut[c].next;
  tc->cut[c].next += (size_t)fit * size;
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
  atomic_store_explicit(&pool[c].count, atomic_load_explicit(&pool[c].count, memory_order_relaxed) + 1,
                        memory_order_relaxed);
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
  if (size != 0) large_free(p, size);
}

void *rt_realloc(void *p, int64_t old_size, int64_t new_size) {
  bool old_small = (uint64_t)(old_size - 1) < SMALL_MAX;
  bool new_small = (uint64_t)(new_size - 1) < SMALL_MAX;
  if (old_small && new_small && size_class((uint64_t)old_size) == size_class((uint64_t)new_size))
    return p;
  if (old_size > SMALL_MAX && new_size > SMALL_MAX) {
    unsigned ko, kn;
    if (large_class((uint64_t)old_size, &ko) && large_class((uint64_t)new_size, &kn) && ko == kn)
      return p;
    void *q = large_alloc(new_size, false);
    int64_t n = old_size < new_size ? old_size : new_size;
    if (n > 0) memcpy(q, p, (size_t)n);
    large_free(p, old_size);
    return q;
  }
  void *q = rt_alloc(new_size);
  int64_t n = old_size < new_size ? old_size : new_size;
  if (n > 0) memcpy(q, p, (size_t)n);
  rt_free(p, old_size);
  return q;
}
#endif  // !RT_ASAN
