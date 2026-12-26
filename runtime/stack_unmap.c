// Batch unmapping of surplus task stacks. Kept out of sched.c: the sort
// and unmap loop are cold, and retaining them there shifts the hot paths
// under LTO (spawn-many measured ~12% slower with the code in sched.c,
// though it never ran). The pool is detached under its lock first, so the
// unmap loop itself never takes a lock.
#include "rt_internal.h"
#include <stdlib.h>
#include <sys/mman.h>

// Same definition as STACK_LINK in sched.c: the free-list link lives in
// the last 8 bytes of the stack, below the top.
#define STACK_LINK(top) (*(uint8_t **)((top) - 8))

static int cmp_stack_ptr(const void *a, const void *b) {
  uintptr_t x = (uintptr_t)*(uint8_t *const *)a, y = (uintptr_t)*(uint8_t *const *)b;
  return x < y ? -1 : x > y;
}

void unmap_surplus(rt_spin *lock, uint8_t **head, _Atomic int *n, _Atomic int64_t *live, size_t one) {
  if (atomic_load(n) == 0) return;
  rt_spin_lock(lock);
  uint8_t *l = *head;
  int count = atomic_load(n);
  *head = NULL;
  atomic_store(n, 0);
  rt_spin_unlock(lock);
  if (!count) return;
  uint8_t *failed;
  int nfailed;
  unmap_stack_list(l, count, one, live, &failed, &nfailed);
  if (nfailed) {
    rt_spin_lock(lock);
    uint8_t *tail = failed;
    while (STACK_LINK(tail)) tail = STACK_LINK(tail);
    STACK_LINK(tail) = *head;
    *head = failed;
    atomic_fetch_add(n, nfailed);
    rt_spin_unlock(lock);
  }
}

__attribute__((noinline)) void unmap_stack_list(uint8_t *list, int n, size_t one, _Atomic int64_t *live,
                      uint8_t **failed, int *nfailed) {
  *failed = NULL;
  *nfailed = 0;
  if (!n) return;
  uint8_t **v = malloc((size_t)n * sizeof *v);
  if (!v) {  // hand the list back whole; the next pass retries
    *failed = list;
    *nfailed = n;
    return;
  }
  for (int i = 0; i < n; i++) {
    v[i] = list;
    list = STACK_LINK(list);
  }
  qsort(v, (size_t)n, sizeof *v, cmp_stack_ptr);
  // Unmap neighbours together: a run is capped at 256 so no single munmap
  // holds the process-wide memory lock for long. Sorted surplus usually
  // coalesces into runs near that cap anyway. A run whose munmap fails is
  // returned rather than dropped: the mapping is still there.
  for (int i = 0; i < n;) {
    int j = i + 1;
    while (j < n && v[j] == v[j - 1] + one && j - i < 256) j++;
    if (munmap(v[i] - one, (size_t)(j - i) * one) == 0) {
      atomic_fetch_sub(live, j - i);
    } else {
      for (int k = i; k < j; k++) {
        STACK_LINK(v[k]) = *failed;
        *failed = v[k];
      }
      *nfailed += j - i;
    }
    i = j;
  }
  free(v);
}
