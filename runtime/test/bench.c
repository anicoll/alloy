// Microbenchmarks. ns per operation.
#include "t.h"

static void id(void *env, void *res) { *(int64_t *)res = *(int64_t *)env; }
static void tree(void *env, void *res) {
  int64_t n = *(int64_t *)env;
  if (n < 2) {
    *(int64_t *)res = n;
    return;
  }
  scope_t s;
  rt_scope_init(&s);
  int64_t a = n - 1, b = n - 2;
  void *x = spawn(&s, tree, ENV(a), 8), *y = spawn(&s, tree, ENV(b), 8);
  *(int64_t *)res = *(int64_t *)rt_task_wait(x) + *(int64_t *)rt_task_wait(y);
  rt_task_release(x);
  rt_task_release(y);
  rt_scope_join(&s);
}
static void nop(void *env, void *res) { (void)env, (void)res; }
typedef struct { void *in, *out; } pipe_t;
static void echo(void *env, void *res) {
  (void)res;
  pipe_t p = *(pipe_t *)env;
  int64_t v;
  while (rt_chan_recv(p.in, &v)) rt_chan_send(p.out, &v);
}
static void report(const char *name, int64_t t0, int64_t n) {
  printf("%-28s %7.1f ns/op\n", name, (double)(rt_mono_ns() - t0) / (double)n);
  fflush(stdout);
}

static void *volatile vp;
#define SLOTS 1024
__attribute__((noinline)) static void alloc_bench(const char *name, int use_rt, int mixed) {
  static void *slot[SLOTS];
  static int64_t size[SLOTS];
  memset(slot, 0, sizeof slot);
  uint64_t r = 1;
  const int n = 20000000;
  int64_t t0 = rt_mono_ns();
  for (int i = 0; i < n; i++) {
    r = r * 6364136223846793005u + 1442695040888963407u;
    int s = (r >> 33) % SLOTS;
    int64_t sz = mixed ? 16 + (r >> 48) % 500 : 32;
    if (use_rt) {
      if (slot[s]) rt_free(slot[s], size[s]);
      slot[s] = rt_alloc(sz);
    } else {
      if (slot[s]) free(slot[s]);
      slot[s] = malloc(sz);
    }
    size[s] = sz;
    *(char *)slot[s] = 1;
  }
  report(name, t0, n);
  for (int s = 0; s < SLOTS; s++)
    if (slot[s]) use_rt ? rt_free(slot[s], size[s]) : free(slot[s]);
}
__attribute__((noinline)) static void pair_bench(int use_rt) {
  const int n = 50000000;
  int64_t t0 = rt_mono_ns();
  for (int i = 0; i < n; i++) {
    if (use_rt) {
      void *p = rt_alloc(48);
      vp = p;
      rt_free(p, 48);
    } else {
      void *p = malloc(48);
      vp = p;
      free(p);
    }
  }
  report(use_rt ? "alloc+free pair rt" : "alloc+free pair malloc", t0, n);
}

int32_t alloy_main(void) {
  pair_bench(1);
  pair_bench(0);
  alloc_bench("churn 32B rt", 1, 0);
  alloc_bench("churn 32B malloc", 0, 0);
  alloc_bench("churn 16..515B rt", 1, 1);
  alloc_bench("churn 16..515B malloc", 0, 1);

  scope_t s;
  rt_scope_init(&s);
  int N = 200000;
  int64_t t0 = rt_mono_ns();
  for (int64_t i = 0; i < N; i++) {
    void *t = spawn(&s, id, ENV(i), 8);
    rt_task_wait(t);
    rt_task_release(t);
  }
  report("spawn+join", t0, N);
  N = 1000000;
  t0 = rt_mono_ns();
  for (int i = 0; i < N; i++) go(&s, nop, NULL, 0);
  rt_scope_join(&s);
  report("spawn many, join all", t0, N);

  for (int rep = 0; rep < 3; rep++) {
    rt_scope_init(&s);
    int64_t n = 20;
    t0 = rt_mono_ns();
    void *t = spawn(&s, tree, ENV(n), 8);
    rt_task_wait(t);
    rt_task_release(t);
    rt_scope_join(&s);
    report("fib(20) per task", t0, 21891);
  }

  for (int cap = 0; cap <= 128; cap += 128) {
    rt_scope_init(&s);
    pipe_t p = {rt_chan_new(8, cap, NULL), rt_chan_new(8, cap, NULL)};
    go(&s, echo, ENV(p));
    N = 300000;
    t0 = rt_mono_ns();
    for (int64_t i = 0, v; i < N; i++) {
      rt_chan_send(p.in, &i);
      rt_chan_recv(p.out, &v);
    }
    report(cap ? "ping-pong buffered" : "ping-pong unbuffered", t0, N);
    rt_chan_close(p.in);
    rt_scope_join(&s);
  }
  uint64_t mu = 0;
  t0 = rt_mono_ns();
  for (int i = 0; i < 10000000; i++) rt_mutex_lock(&mu), rt_mutex_unlock(&mu);
  report("mutex lock+unlock", t0, 10000000);
  return 0;
}
