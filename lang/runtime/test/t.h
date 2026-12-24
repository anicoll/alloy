// Shared by the runtime tests: each test defines alloy_main.
#ifndef RT_TEST_H
#define RT_TEST_H
#ifndef _GNU_SOURCE
#define _GNU_SOURCE
#endif
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "../alloy_rt.h"

#define CHECK(x)                                                        \
  do {                                                                  \
    if (!(x)) {                                                         \
      fprintf(stderr, "%s:%d: check failed: %s\n", __FILE__, __LINE__, #x); \
      rt_exit(1);                                                       \
    }                                                                   \
  } while (0)

typedef struct { _Alignas(16) uint64_t w[8]; } scope_t;

// Starts f(env, result) in s. The env is copied in.
static inline void *spawn(scope_t *s, rt_entry_fn f, const void *env, int64_t n, int64_t res) {
  void *t = rt_task_new(s, f, n, res, NULL);
  if (n) memcpy(rt_task_env(t), env, (size_t)n);
  rt_task_start(t);
  return t;
}
static inline void go(scope_t *s, rt_entry_fn f, const void *env, int64_t n) {
  rt_task_release(spawn(s, f, env, n, 0));
}
#define ENV(x) &(x), sizeof(x)
// Iteration counts shrink under sanitizers.
#ifdef __SANITIZE_THREAD__
#define SCALE(n) ((n) / 50)
#else
#define SCALE(n) (n)
#endif
#endif
