// Each mode must end the process in a particular way; run.sh checks.
#include "t.h"

static volatile int sink;
__attribute__((noinline)) static int deep(int n) {
  volatile char pad[512];
  pad[0] = (char)n;
  if (n == sink) return 0;
  return deep(n + 1) + pad[0];
}
static void deep_task(void *env, void *res) {
  (void)env;
  (void)res;
  deep(1);
}
static void stuck(void *env, void *res) {
  (void)res;
  int64_t v;
  rt_chan_recv(*(void **)env, &v);
}
static void boom(void *env, void *res) {
  (void)env;
  (void)res;
  rt_panic("in task", 7, "a.alloy", 7, 3);
}

int32_t alloy_main(void) {
  const uint8_t *a;
  int64_t n;
  CHECK(rt_argc() > 1);
  a = rt_argv(1, &n);
  const char *m = (const char *)a;
  scope_t s;
  rt_scope_init(&s);
  rt_out_write((const uint8_t *)"before\n", 7);
  if (!strcmp(m, "overflow")) deep(1);
  if (!strcmp(m, "overflow-task")) go(&s, deep_task, NULL, 0);
  if (!strcmp(m, "deadlock")) {
    int64_t v;
    rt_chan_recv(rt_chan_new(8, 0, NULL), &v);
  }
  if (!strcmp(m, "deadlock-tasks")) {
    void *ch = rt_chan_new(8, 0, NULL);
    for (int i = 0; i < 50; i++) go(&s, stuck, ENV(ch));
  }
  if (!strcmp(m, "deadlock-mutex")) {
    uint64_t mu = 0;
    rt_mutex_lock(&mu);
    rt_mutex_lock(&mu);
  }
  if (!strcmp(m, "deadlock-select")) rt_select(NULL, 0, false);
  if (!strcmp(m, "starved")) {  // run with ALLOY_MAX_STACKS=10
    void *ch = rt_chan_new(8, 0, NULL);
    for (int i = 0; i < 50; i++) go(&s, stuck, ENV(ch));
  }
  if (!strcmp(m, "index")) rt_panic_index(5, 3, "a.alloy", 7, 12);
  if (!strcmp(m, "slice")) rt_panic_slice(5, 3, "a.alloy", 7, 12);
  if (!strcmp(m, "div")) rt_panic_div("a.alloy", 7, 12);
  if (!strcmp(m, "int-overflow")) rt_panic_overflow(INT64_MAX, 1, '+', "a.alloy", 7, 12);
  if (!strcmp(m, "int-overflow-neg")) rt_panic_overflow(INT64_MIN, 0, 0, "a.alloy", 7, 12);
  if (!strcmp(m, "panic-task")) go(&s, boom, NULL, 0);
  if (!strcmp(m, "send-closed")) {
    void *ch = rt_chan_new(8, 1, NULL);
    rt_chan_close(ch);
    int64_t v = 0;
    rt_chan_send(ch, &v);
  }
  if (!strcmp(m, "wait-twice")) {
    sink = 100;
    void *t = spawn(&s, deep_task, NULL, 0, 0);
    sink = 100;
    rt_task_wait(t);
    rt_task_wait(t);
  }
  if (!strcmp(m, "exit")) rt_exit(7);
  rt_scope_join(&s);
  return 3;
}
