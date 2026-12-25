#include "t.h"

static void sq(void *env, void *res) { *(int64_t *)res = *(int64_t *)env * *(int64_t *)env; }

typedef struct { void *in, *out; } pipe_t;
static void echo(void *env, void *res) {
  (void)res;
  pipe_t p = *(pipe_t *)env;
  int64_t v;
  while (rt_chan_recv(p.in, &v)) CHECK(rt_chan_send(p.out, &v));
  rt_chan_close(p.out);
}

typedef struct { uint64_t *mu; int64_t *count; } inc_t;
static void inc(void *env, void *res) {
  (void)res;
  inc_t e = *(inc_t *)env;
  for (int i = 0; i < 1000; i++) {
    rt_mutex_lock(e.mu);
    ++*e.count;
    if (i % 100 == 0) rt_yield();
    rt_mutex_unlock(e.mu);
  }
}

static void say(void *env, void *res) {
  (void)res;
  rt_sleep_ns(*(int64_t *)env * 1000000);
  char b[32];
  int n = snprintf(b, sizeof b, "slept %d\n", (int)*(int64_t *)env);
  rt_out_write((uint8_t *)b, n);
}

int32_t alloy_main(void) {
  scope_t s;
  rt_scope_init(&s);
  int64_t sum = 0;
  for (int64_t i = 0; i < 1000; i++) {
    void *t = spawn(&s, sq, ENV(i), 8);
    sum += *(int64_t *)rt_task_wait(t);
    rt_task_release(t);
  }
  CHECK(sum == 332833500);
  for (int cap = 0; cap < 5; cap += 4) {  // ping-pong
    pipe_t p = {rt_chan_new(8, cap, NULL), rt_chan_new(8, cap, NULL)};
    go(&s, echo, ENV(p));
    for (int64_t i = 0; i < SCALE(100000); i++) {
      int64_t v = -1;
      CHECK(rt_chan_send(p.in, &i));
      CHECK(rt_chan_recv(p.out, &v));
      CHECK(v == i);
    }
    rt_chan_close(p.in);
    int64_t v;
    CHECK(!rt_chan_recv(p.out, &v));
    rt_scope_join(&s);
    rt_scope_init(&s);
    rt_chan_release(p.in);
    rt_chan_release(p.out);
  }
  uint64_t mu = 0;
  int64_t count = 0;
  inc_t e = {&mu, &count};
  for (int i = 0; i < 100; i++) go(&s, inc, ENV(e));
  rt_scope_join(&s);
  CHECK(count == 100000);
  rt_scope_init(&s);
  for (int64_t ms = 30; ms > 0; ms -= 10) go(&s, say, ENV(ms));
  rt_scope_join(&s);
  rt_out_write((const uint8_t *)"ok\n", 3);
  return 0;
}
