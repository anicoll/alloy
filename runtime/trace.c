// The stack trace of a panic, from the table alloyc appends to the executable
// (see driver/backtrace.go). Nothing here runs unless the program panics.
#include "rt_internal.h"
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>

#if defined(__linux__)
#include <fcntl.h>
#include <sys/stat.h>
#include <unwind.h>

#define MAX_DEPTH 512
#define MAX_PRINT 64

struct entry {
  uint64_t addr;
  int64_t frame; // -1: not Alloy code
};
struct frame {
  uint32_t name, file, line, parent;
};
struct table {
  uint32_t nentries, nframes;
  const struct entry *entries;
  const struct frame *frames;
  const char *strs;
};

static int load(struct table *t) {
  int fd = open("/proc/self/exe", O_RDONLY | O_CLOEXEC);
  if (fd < 0) return 0;
  struct stat st;
  char tail[16];
  uint64_t len = 0;
  char *b = NULL;
  if (fstat(fd, &st) == 0 && st.st_size > 16 && pread(fd, tail, 16, st.st_size - 16) == 16 &&
      memcmp(tail + 8, "ALYTRC01", 8) == 0) {
    memcpy(&len, tail, 8);
    if (len >= 8 && len <= (uint64_t)st.st_size - 16) b = malloc(len + 1);
    if (b && pread(fd, b, len, st.st_size - 16 - (off_t)len) != (ssize_t)len) b = NULL;
  }
  close(fd);
  if (!b) return 0;
  b[len] = 0;
  memcpy(&t->nentries, b, 4);
  memcpy(&t->nframes, b + 4, 4);
  uint64_t need = 8 + (uint64_t)t->nentries * sizeof *t->entries + (uint64_t)t->nframes * sizeof *t->frames;
  if (need > len) return 0;
  t->entries = (const struct entry *)(b + 8);
  t->frames = (const struct frame *)(b + 8 + (uint64_t)t->nentries * sizeof *t->entries);
  t->strs = b + need;
  return 1;
}

struct walk {
  uintptr_t pc[MAX_DEPTH];
  int n;
};

static _Unwind_Reason_Code step(struct _Unwind_Context *c, void *arg) {
  struct walk *w = arg;
  int before = 0;
  uintptr_t ip = _Unwind_GetIPInfo(c, &before);
  if (ip == 0 || w->n == MAX_DEPTH) return _URC_END_OF_STACK;
  // A return address points after the call.
  w->pc[w->n++] = before ? ip : ip - 1;
  return _URC_NO_REASON;
}

static const struct entry *find(const struct table *t, uint64_t pc) {
  uint32_t lo = 0, hi = t->nentries;
  while (lo < hi) {
    uint32_t mid = lo + (hi - lo) / 2;
    if (t->entries[mid].addr <= pc) lo = mid + 1;
    else hi = mid;
  }
  return lo ? &t->entries[lo - 1] : NULL;
}

static void out(const char *s, size_t n) { rt_write(2, (const uint8_t *)s, (int64_t)n); }

static void line(const char *name, const char *file, uint32_t no) {
  char b[1024];
  size_t n = 0;
#define PUT(s)                                                                                     \
  for (const char *p = (s); *p && n < sizeof b - 32; p++) b[n++] = *p
  PUT("  ");
  PUT(name);
  PUT("\n");
  if (*file) {
    PUT("      ");
    PUT(file);
    if (no) {
      char num[16];
      int i = sizeof num - 1;
      num[i] = 0;
      do num[--i] = (char)('0' + no % 10), no /= 10;
      while (no);
      PUT(":");
      PUT(num + i);
    }
    PUT("\n");
  }
#undef PUT
  out(b, n);
}

RT_COLD void rt_print_trace(void) { rt_print_trace_as("stack trace:\n"); }

RT_COLD void rt_print_trace_as(const char *title) {
  const char *env = getenv("ALLOY_BACKTRACE");
  if (env && env[0] == '0' && env[1] == 0) return;
  static struct table t;  // kept: a guarded panic isn't the last. Callers take turns.
  static int loaded;
  if (!loaded) loaded = load(&t) ? 1 : -1;
  if (loaded < 0) return;
  struct walk w;
  w.n = 0;
  _Unwind_Backtrace(step, &w);
  int printed = 0;
  for (int i = 0; i < w.n; i++) {
    const struct entry *e = find(&t, w.pc[i]);
    if (!e || e->frame < 0) continue;
    for (uint32_t f = (uint32_t)e->frame; f < t.nframes; f = t.frames[f].parent) {
      if (printed == 0) out(title, strlen(title));
      if (++printed > MAX_PRINT) {
        out("  ...\n", 6);
        return;
      }
      line(t.strs + t.frames[f].name, t.strs + t.frames[f].file, t.frames[f].line);
    }
  }
}
// rt_trace_place writes to s the file:line of the innermost call outside package
// testing, and returns its length, or 0 if it isn't known. One task at a time
// calls it.
size_t rt_trace_place(char *s, size_t cap) {
  static struct table t;
  static struct walk w;
  static int loaded;
  if (!loaded) loaded = load(&t) ? 1 : -1;
  if (loaded < 0) return 0;
  w.n = 0;
  _Unwind_Backtrace(step, &w);
  for (int i = 0; i < w.n; i++) {
    const struct entry *e = find(&t, w.pc[i]);
    if (!e || e->frame < 0) continue;
    for (uint32_t f = (uint32_t)e->frame; f < t.nframes; f = t.frames[f].parent) {
      const char *file = t.strs + t.frames[f].file;
      if (!*file || strncmp(file, "std/testing/", 12) == 0) continue;
      int n = snprintf(s, cap, "%s:%u", file, t.frames[f].line);
      return n < 0 ? 0 : (size_t)n < cap ? (size_t)n : cap - 1;
    }
  }
  return 0;
}
#ifdef RT_COUNT_ALLOC
// The same outside all of std, for t.MaxAllocs, with a table and a walk of its
// own as both may run at the same time. It is apart so that programs other
// than tests are built as before.
size_t rt_trace_user_place(char *s, size_t cap) {
  static struct table t;
  static struct walk w;
  static int loaded;
  if (!loaded) loaded = load(&t) ? 1 : -1;
  if (loaded < 0) return 0;
  w.n = 0;
  _Unwind_Backtrace(step, &w);
  for (int i = 0; i < w.n; i++) {
    const struct entry *e = find(&t, w.pc[i]);
    if (!e || e->frame < 0) continue;
    for (uint32_t f = (uint32_t)e->frame; f < t.nframes; f = t.frames[f].parent) {
      const char *file = t.strs + t.frames[f].file;
      if (!*file || strncmp(file, "std/", 4) == 0) continue;
      int n = snprintf(s, cap, "%s:%u", file, t.frames[f].line);
      return n < 0 ? 0 : (size_t)n < cap ? (size_t)n : cap - 1;
    }
  }
  return 0;
}
#endif
#else
size_t rt_trace_place(char *s, size_t cap) {
  (void)s, (void)cap;
  return 0;
}
#ifdef RT_COUNT_ALLOC
size_t rt_trace_user_place(char *s, size_t cap) {
  (void)s, (void)cap;
  return 0;
}
#endif
void rt_print_trace(void) {}
void rt_print_trace_as(const char *title) { (void)title; }
#endif
