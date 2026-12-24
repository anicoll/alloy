// A million short tasks, 20k blocked at once, select, cancellation, mutex.
#include "t.h"

static void add(void *env, void *res) {
  (void)res;
  __atomic_add_fetch(*(int64_t **)env, 1, __ATOMIC_RELAXED);
}
static void tree(void *env, void *res) {  // recursive spawn + wait
  int64_t n = *(int64_t *)env;
  if (n < 2) {
    *(int64_t *)res = n;
    return;
  }
  scope_t s;
  rt_scope_init(&s);
  int64_t a = n - 1, b = n - 2;
  void *x = spawn(&s, tree, ENV(a), 8);
  void *y = spawn(&s, tree, ENV(b), 8);
  *(int64_t *)res = *(int64_t *)rt_task_wait(x) + *(int64_t *)rt_task_wait(y);
  rt_task_release(x);
  rt_task_release(y);
  rt_scope_join(&s);
}

typedef struct { void *in, *out; } two_t;
static void blocked(void *env, void *res) {
  (void)res;
  two_t e = *(two_t *)env;
  int64_t v, one = 1;
  CHECK(!rt_chan_recv(e.in, &v));
  CHECK(rt_chan_send(e.out, &one));
}

typedef struct { void *ch[3]; int64_t n; } sel_t;
static void producer(void *env, void *res) {
  (void)res;
  sel_t *e = env;
  for (int64_t i = 0; i < e->n; i++) CHECK(rt_chan_send(e->ch[0], &i));
}
// Sends on ch[1] and receives from ch[0] through select.
static void mixer(void *env, void *res) {
  sel_t *e = env;
  int64_t got = 0, sum = 0, in, out = 0, sent = 0;
  while (got < e->n || sent < e->n) {
    rt_select_case c[2];
    int n = 0, ri = -1, si = -1;
    if (got < e->n) ri = n, c[n++] = (rt_select_case){e->ch[0], &in, 0, 0};
    if (sent < e->n) si = n, c[n++] = (rt_select_case){e->ch[1], &out, 1, 0};
    int64_t k = rt_select(c, n, false);
    if (k == ri) {
      CHECK(c[k].ok);
      sum += in, got++;
    } else {
      CHECK(k == si);
      sent++, out++;
    }
  }
  *(int64_t *)res = sum;
}
static void drain(void *env, void *res) {
  sel_t *e = env;
  int64_t v, sum = 0;
  for (int64_t i = 0; i < e->n; i++) {
    CHECK(rt_chan_recv(e->ch[1], &v));
    sum += v;
  }
  *(int64_t *)res = sum;
}

typedef struct { void *ch; void *ready; int kind; } c_t;
static void victim(void *env, void *res) {
  (void)res;
  c_t e = *(c_t *)env;
  int64_t v = 7;
  CHECK(rt_chan_send(e.ready, &v));
  switch (e.kind) {
    case 0: CHECK(!rt_chan_recv(e.ch, &v)); break;
    case 1: CHECK(!rt_chan_send(e.ch, &v)); break;
    case 2: {
      rt_select_case c[2] = {{e.ch, &v, 0, 0}, {e.ch, &v, 0, 0}};
      CHECK(rt_select(c, 2, false) == -1);
      break;
    }
    case 3: rt_sleep_ns(100LL * 1000000000); break;
    case 4: {  // a nested scope must be reached too
      scope_t s;
      rt_scope_init(&s);
      c_t in = e;
      in.kind = 0;
      go(&s, victim, ENV(in));
      rt_scope_join(&s);
      break;
    }
    case 5: while (!rt_cancelled()) rt_yield(); break;
  }
  CHECK(rt_cancelled());
}

int32_t alloy_main(void) {
  int64_t t0 = rt_mono_ns();
  scope_t s;
  rt_scope_init(&s);
  int64_t count = 0, *cp = &count;
  for (int i = 0; i < SCALE(1000000); i++) go(&s, add, ENV(cp));
  rt_scope_join(&s);
  CHECK(count == SCALE(1000000));
  fprintf(stderr, "1M tasks: %.0f ms\n", (rt_mono_ns() - t0) / 1e6);

  rt_scope_init(&s);
  int64_t n = SCALE(1) ? 20 : 12;
  t0 = rt_mono_ns();
  void *t = spawn(&s, tree, ENV(n), 8);
  CHECK(*(int64_t *)rt_task_wait(t) == (n == 20 ? 6765 : 144));
  rt_task_release(t);
  rt_scope_join(&s);
  fprintf(stderr, "fib(20) tree of tasks: %.0f ms\n", (rt_mono_ns() - t0) / 1e6);

  rt_scope_init(&s);
  t0 = rt_mono_ns();
  two_t e = {rt_chan_new(8, 0, NULL), rt_chan_new(8, 100, NULL)};
  const char *nb = getenv("NBLOCKED");
  int64_t N = nb ? atol(nb) : SCALE(1) ? 20000 : 1000, v, one = 1;
  for (int i = 0; i < N; i++) go(&s, blocked, ENV(e));
  rt_sleep_ns(20 * 1000000);
  fprintf(stderr, "  spawn+block %.0f ms\n", (rt_mono_ns() - t0) / 1e6);
  rt_chan_close(e.in);
  for (int i = 0; i < N; i++) CHECK(rt_chan_recv(e.out, &v) && v == one);
  rt_scope_join(&s);
  fprintf(stderr, "%ld blocked tasks: %.0f ms\n", (long)N, (rt_mono_ns() - t0) / 1e6);

  for (int cap = 0; cap < 3; cap++) {
    rt_scope_init(&s);
    sel_t se = {{rt_chan_new(8, cap, NULL), rt_chan_new(8, cap, NULL), NULL}, SCALE(50000)};
    go(&s, producer, ENV(se));
    void *m = spawn(&s, mixer, ENV(se), 8), *d = spawn(&s, drain, ENV(se), 8);
    int64_t want = se.n * (se.n - 1) / 2;
    CHECK(*(int64_t *)rt_task_wait(m) == want);
    CHECK(*(int64_t *)rt_task_wait(d) == want);
    rt_task_release(m);
    rt_task_release(d);
    rt_scope_join(&s);
    rt_chan_release(se.ch[0]);
    rt_chan_release(se.ch[1]);
  }

  // default, closed
  void *ch = rt_chan_new(8, 1, NULL);
  rt_select_case c = {ch, &v, 0, 0};
  CHECK(rt_select(&c, 1, true) == -1);
  rt_chan_close(ch);
  CHECK(rt_select(&c, 1, false) == 0 && !c.ok);
  rt_chan_release(ch);

  for (int round = 0; round < SCALE(3000); round++) {
    rt_scope_init(&s);
    c_t ce = {rt_chan_new(8, 0, NULL), rt_chan_new(8, 8, NULL), round % 6};
    for (int i = 0; i < 4; i++) go(&s, victim, ENV(ce));
    if (round % 3)
      for (int i = 0; i < 4; i++) CHECK(rt_chan_recv(ce.ready, &v));
    if (round % 100 == 1) rt_sleep_ns(100000);
    rt_scope_cancel(&s);
    rt_scope_join(&s);
    rt_chan_release(ce.ch);
    rt_chan_release(ce.ready);
  }
  // timeouts racing with sends
  rt_scope_init(&s);
  for (int i = 0; i < SCALE(2000); i++) rt_sleep_ns(rt_mono_ns() % 3000);
  rt_scope_join(&s);
  printf("ok\n");
  return 0;
}
