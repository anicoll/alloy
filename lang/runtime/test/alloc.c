// Allocator stress: random sizes, fill patterns that would expose overlap or
// reuse of live blocks, cross-task (so cross-thread) frees, realloc, alignment.
#include "t.h"

typedef struct { uint8_t *p; int64_t n; uint8_t tag; } blk;

static int64_t pick(uint64_t r) {
  switch (r % 16) {
    case 0: return 0;
    case 1: return 1 + (r >> 8) % 40000;
    case 2: return (r >> 8) % 100 == 0 ? (r >> 16) % 600000 : (r >> 8) % 4096;
    case 3: return (int64_t)1 << ((r >> 8) % 17);
    case 4: return ((int64_t)1 << ((r >> 8) % 17)) + 1;
    default: return 1 + (r >> 8) % 256;
  }
}
static void fill(blk b) { memset(b.p, b.tag, (size_t)b.n); }
static void verify(blk b, int64_t n) {
  for (int64_t i = 0; i < n; i++) CHECK(b.p[i] == b.tag);
}

typedef struct { void *ch; int id; } arg_t;
#define LIVE 500
static void worker(void *env, void *res) {
  (void)res;
  arg_t a = *(arg_t *)env;
  uint64_t r = 0x9e3779b97f4a7c15u * (uint64_t)(a.id + 1);
  blk live[LIVE] = {0};
  for (int i = 0; i < SCALE(200000); i++) {
    r ^= r << 13, r ^= r >> 7, r ^= r << 17;
    int s = (int)((r >> 40) % LIVE);
    blk b = live[s];
    int op = (int)((r >> 32) % 8);
    if (b.p) verify(b, b.n);
    if (b.p && op == 0) {  // hand to another task
      rt_select_case c = {a.ch, &b, 1, 0};
      if (rt_select(&c, 1, true) < 0) rt_free(b.p, b.n);
      b.p = NULL;
    } else if (b.p && op == 1) {
      int64_t n = pick(r);
      b.p = rt_realloc(b.p, b.n, n);
      CHECK(((uintptr_t)b.p & 15) == 0);
      verify(b, n < b.n ? n : b.n);
      b.n = n;
      fill(b);
    } else {
      if (b.p) rt_free(b.p, b.n);
      b.n = pick(r);
      b.tag = (uint8_t)(r >> 56);
      if (op == 2) {
        b.p = rt_alloc_zeroed(b.n);
        for (int64_t k = 0; k < b.n; k++) CHECK(b.p[k] == 0);
      } else {
        b.p = rt_alloc(b.n);
      }
      CHECK(b.p && ((uintptr_t)b.p & 15) == 0);
      fill(b);
    }
    live[s] = b;
    blk in;
    rt_select_case c = {a.ch, &in, 0, 0};
    if (op == 3 && rt_select(&c, 1, true) == 0) {
      verify(in, in.n);
      rt_free(in.p, in.n);
    }
    if (i % 1000 == 0) rt_yield();
  }
  for (int s = 0; s < LIVE; s++)
    if (live[s].p) verify(live[s], live[s].n), rt_free(live[s].p, live[s].n);
}

int32_t alloy_main(void) {
  void *ch = rt_chan_new(sizeof(blk), 64, NULL);
  scope_t s;
  rt_scope_init(&s);
  for (int i = 0; i < 8; i++) {
    arg_t a = {ch, i};
    go(&s, worker, ENV(a));
  }
  rt_scope_join(&s);
  blk in;
  rt_select_case c = {ch, &in, 0, 0};
  while (rt_select(&c, 1, true) == 0) verify(in, in.n), rt_free(in.p, in.n);
  rt_chan_release(ch);
  printf("ok\n");
  return 0;
}
