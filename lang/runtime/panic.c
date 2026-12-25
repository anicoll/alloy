// Panics and exit. A panic never unwinds: flush, print, exit 2.
#include "rt_internal.h"
#include <stdlib.h>
#include <unistd.h>

static atomic_flag panicking = ATOMIC_FLAG_INIT;

// Builds "panic: MSG\n    at FILE:LINE\n" and writes it in one call.
struct msg {
  char b[4096];
  size_t n;
};
static void put(struct msg *m, const char *s, size_t n) {
  size_t room = sizeof m->b - m->n;
  if (n > room) n = room;
  memcpy(m->b + m->n, s, n);
  m->n += n;
}
static void puts_(struct msg *m, const char *s) { put(m, s, strlen(s)); }
static void putint(struct msg *m, int64_t v) {
  char t[24];
  int i = sizeof t;
  uint64_t u = v < 0 ? -(uint64_t)v : (uint64_t)v;
  do t[--i] = (char)('0' + u % 10), u /= 10;
  while (u);
  if (v < 0) t[--i] = '-';
  put(m, t + i, sizeof t - (size_t)i);
}

static void begin(struct msg *m) {
  // Only the first panic reports; later ones wait for the exit.
  if (atomic_flag_test_and_set(&panicking))
    for (;;) pause();
  rt_out_flush_panic();
  m->n = 0;
  puts_(m, "panic: ");
}

static _Noreturn void finish(struct msg *m, const char *file, int64_t file_len, int32_t line) {
  puts_(m, "\n");
  if (file_len > 0) {
    puts_(m, "    at ");
    put(m, file, (size_t)file_len);
    puts_(m, ":");
    putint(m, line);
    puts_(m, "\n");
  }
  rt_write(2, (const uint8_t *)m->b, (int64_t)m->n);
  rt_print_trace();
  _exit(2);
}

RT_COLD _Noreturn void rt_panic(const char *msg, int64_t len, const char *file, int64_t file_len,
                                int32_t line) {
  struct msg m;
  begin(&m);
  // Long messages go out directly so nothing is cut.
  if (len > 2048) {
    rt_write(2, (const uint8_t *)m.b, (int64_t)m.n);
    rt_write(2, (const uint8_t *)msg, len);
    m.n = 0;
  } else {
    put(&m, msg, (size_t)len);
  }
  finish(&m, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_msg(const char *msg) {
  rt_panic(msg, (int64_t)strlen(msg), "", 0, 0);
}

RT_COLD _Noreturn void rt_panic_index(int64_t idx, int64_t len, const char *file, int64_t file_len,
                                      int32_t line) {
  struct msg m;
  begin(&m);
  puts_(&m, "index out of range [");
  putint(&m, idx);
  puts_(&m, "] with length ");
  putint(&m, len);
  finish(&m, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_slice(int64_t idx, int64_t len, const char *file, int64_t file_len,
                                      int32_t line) {
  struct msg m;
  begin(&m);
  puts_(&m, "slice bounds out of range [");
  putint(&m, idx);
  puts_(&m, "] with length ");
  putint(&m, len);
  finish(&m, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_div(const char *file, int64_t file_len, int32_t line) {
  struct msg m;
  begin(&m);
  puts_(&m, "integer divide by zero");
  finish(&m, file, file_len, line);
}

_Noreturn void rt_exit(int32_t code) {
  rt_out_flush();
  exit(code);
}
