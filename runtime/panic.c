// Panics and exit. A panic never unwinds: flush, print, exit 2. In a guarded
// call it ends only that call (see sched.c).
#include "rt_internal.h"
#include <stdlib.h>
#include <unistd.h>

static atomic_flag panicking = ATOMIC_FLAG_INIT;  // one is being reported

// Builds "panic: MSG\n    at FILE:LINE\n" and writes it in one call.
struct msg {
  bool guarded;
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

static void begin(struct msg *m, bool fatal) {
  bool first = true;
  m->guarded = !fatal && rt_panic_guarded(&first);
  if (!first) rt_panic_unwind();
  // If the program ends, only the first panic reports: later ones wait here.
  if (atomic_flag_test_and_set_explicit(&panicking, memory_order_acquire)) {
    rt_block_enter();  // standard error may be stuck, but others can run
    while (atomic_flag_test_and_set_explicit(&panicking, memory_order_acquire)) usleep(100);
    rt_block_exit();
  }
  rt_out_flush_panic(m->guarded);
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
  if (m->guarded) {
    atomic_flag_clear_explicit(&panicking, memory_order_release);
    rt_panic_unwind();
  }
  _exit(2);
}

static _Noreturn void panic(bool fatal, const char *msg, int64_t len, const char *file,
                            int64_t file_len, int32_t line) {
  struct msg m;
  begin(&m, fatal);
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

RT_COLD _Noreturn void rt_panic(const char *msg, int64_t len, const char *file, int64_t file_len,
                                int32_t line) {
  panic(false, msg, len, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_msg(const char *msg) {
  panic(false, msg, (int64_t)strlen(msg), "", 0, 0);
}

RT_COLD _Noreturn void rt_fatal(const char *msg) {
  panic(true, msg, (int64_t)strlen(msg), "", 0, 0);
}

RT_COLD _Noreturn void rt_panic_index(int64_t idx, int64_t len, const char *file, int64_t file_len,
                                      int32_t line) {
  struct msg m;
  begin(&m, false);
  puts_(&m, "index out of range [");
  putint(&m, idx);
  puts_(&m, "] with length ");
  putint(&m, len);
  finish(&m, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_slice(int64_t idx, int64_t len, const char *file, int64_t file_len,
                                      int32_t line) {
  struct msg m;
  begin(&m, false);
  puts_(&m, "slice bounds out of range [");
  putint(&m, idx);
  puts_(&m, "] with length ");
  putint(&m, len);
  finish(&m, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_div(const char *file, int64_t file_len, int32_t line) {
  struct msg m;
  begin(&m, false);
  puts_(&m, "integer divide by zero");
  finish(&m, file, file_len, line);
}

RT_COLD _Noreturn void rt_panic_overflow(int64_t x, int64_t y, int64_t op, const char *file,
                                         int64_t file_len, int32_t line) {
  struct msg m;
  begin(&m, false);
  puts_(&m, "integer overflow: ");
  if (op == 0) {
    puts_(&m, "-(");
    putint(&m, x);
    puts_(&m, ")");
  } else {
    char opb[2] = {(char)op, 0};
    putint(&m, x);
    puts_(&m, " ");
    puts_(&m, opb);
    puts_(&m, " ");
    putint(&m, y);
  }
  finish(&m, file, file_len, line);
}

_Noreturn void rt_exit(int32_t code) {
  rt_out_flush();
  exit(code);
}
