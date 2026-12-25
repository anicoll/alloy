// Progress when workers can't get to things: a late timer while every worker
// computes, and tasks queued behind a blocking read. Without the monitor these
// hang. Run with ALLOY_THREADS=1 and 2. Descriptors that tasks wait for must be
// closed by rt_close, which tells the poller that the number may be reused.
#include "t.h"
#include <unistd.h>

static void spin(void *env, void *res) {
  (void)res;
  int *stop = *(int **)env;
  while (!__atomic_load_n(stop, __ATOMIC_ACQUIRE)) {
  }
}

static void reader(void *env, void *res) {
  (void)res;
  int fd = *(int *)env;
  uint8_t b;
  CHECK(rt_read(fd, &b, 1) == 1 && b == 'x');
}

static void writer(void *env, void *res) {
  (void)res;
  int fd = *(int *)env;
  rt_sleep_ns(5000000);
  CHECK(rt_write(fd, (const uint8_t *)"x", 1) == 1);
}

int32_t alloy_main(void) {
  for (int round = 0; round < 3; round++) {
    scope_t s;
    rt_scope_init(&s);
    int stop = 0, *p = &stop;
    for (int i = 0; i < 4; i++) go(&s, spin, ENV(p));
    int64_t t0 = rt_mono_ns();
    rt_sleep_ns(5000000);  // lets the spinners take every worker
    CHECK(rt_mono_ns() - t0 < 2000000000);
    __atomic_store_n(&stop, 1, __ATOMIC_RELEASE);
    rt_scope_join(&s);
  }
  for (int round = 0; round < 3; round++) {
    int fds[4][2];
    scope_t s;
    rt_scope_init(&s);
    for (int i = 0; i < 4; i++) {
      CHECK(pipe(fds[i]) == 0);
      go(&s, reader, ENV(fds[i][0]));
    }
    for (int i = 0; i < 4; i++) go(&s, writer, ENV(fds[i][1]));
    rt_scope_join(&s);
    for (int i = 0; i < 4; i++) rt_close(fds[i][0]), rt_close(fds[i][1]);
  }
  puts("ok");
  return 0;
}
