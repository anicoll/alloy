// The allocator of --sanitize builds: every block is its own malloc, so that
// AddressSanitizer sees each use after free, double free, overflow and leak.
// It also checks the size the program claims to free.
#include <stdio.h>
#include <stdlib.h>

size_t __sanitizer_get_allocated_size(const volatile void *p);
int __sanitizer_get_ownership(const volatile void *p);
void __sanitizer_print_stack_trace(void);

// Apple's AddressSanitizer has no leak detector, and stops at once when asked for one.
#ifdef __APPLE__
#define LEAKS "0"
#else
#define LEAKS "1"
#endif

const char *__asan_default_options(void) {
  return "exitcode=99:detect_leaks=" LEAKS ":detect_stack_use_after_return=1:abort_on_error=0:"
         "allocator_may_return_null=1:alloc_dealloc_mismatch=0";
}

static _Alignas(16) char zero_block[16];

static void check_size(void *p, int64_t size, const char *what) {
  // Blocks not in use are left to free(), which reports them better.
  if (!__sanitizer_get_ownership(p) || __sanitizer_get_allocated_size(p) == (size_t)size) return;
  fprintf(stderr, "ERROR: alloy: %s with size %lld of a block of %zu bytes\n", what, (long long)size,
          __sanitizer_get_allocated_size(p));
  __sanitizer_print_stack_trace();
  _Exit(99);
}

void *rt_alloc(int64_t size) {
  if (size == 0) return zero_block;
  void *p = size < 0 ? NULL : malloc((size_t)size);
  if (!p) rt_panic_msg("out of memory");
  return p;
}

void *rt_alloc_zeroed(int64_t size) {
  void *p = rt_alloc(size);
  if (size) memset(p, 0, (size_t)size);
  return p;
}

void rt_free(void *p, int64_t size) {
  if (size == 0) return;
  check_size(p, size, "free");
  free(p);
}

// Always moves, so that a stale pointer into the old block is caught.
void *rt_realloc(void *p, int64_t old_size, int64_t new_size) {
  void *q = rt_alloc(new_size);
  int64_t n = old_size < new_size ? old_size : new_size;
  if (n > 0) memcpy(q, p, (size_t)n);
  rt_free(p, old_size);
  return q;
}
