// Random access to files. Each returns -errno on failure.
#include "rt_internal.h"
#include <errno.h>
#include <fcntl.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>

// flags are Linux's: std/os spells them out. path needn't end in NUL.
RT_NOINLINE int64_t rt_open_file(const uint8_t *path, int64_t n, int64_t flags, int64_t mode) {
  char s[4096];
  if (n < 0 || (size_t)n >= sizeof s || memchr(path, 0, (size_t)n)) return -EINVAL;
  if (n) memcpy(s, path, (size_t)n);
  s[n] = 0;
  rt_before_block();
  int fd;
  do fd = open(s, os_open_flags(flags) | O_CLOEXEC, (mode_t)mode);
  while (fd < 0 && errno == EINTR);
  int64_t r = fd < 0 ? -(int64_t)errno : fd;
  rt_after_block();
  NOTE((flags & 3) || (flags & 0100) ? 'W' : 'R', s, r >= 0);  // for writing, or made if missing
  return r;
}

// Reads until n bytes are there or the file ends.
RT_NOINLINE int64_t rt_pread(int32_t fd, uint8_t *p, int64_t n, int64_t at) {
  int64_t got = 0;
  rt_before_block();
  while (got < n) {
    ssize_t r = pread(fd, p + got, (size_t)(n - got), at + got);
    if (r < 0 && errno == EINTR) continue;
    if (r < 0) got = -(int64_t)errno;
    if (r <= 0) break;
    got += r;
  }
  rt_after_block();
  return got;
}

RT_NOINLINE int64_t rt_pwrite(int32_t fd, const uint8_t *p, int64_t n, int64_t at) {
  int64_t put = 0;
  rt_before_block();
  while (put < n) {
    ssize_t r = pwrite(fd, p + put, (size_t)(n - put), at + put);
    if (r < 0 && errno == EINTR) continue;
    if (r < 0) {
      put = -(int64_t)errno;
      break;
    }
    put += r;
  }
  rt_after_block();
  return put;
}

#define RESULT(expr)                 \
  rt_before_block();                 \
  int64_t r;                         \
  do r = (int64_t)(expr);            \
  while (r < 0 && errno == EINTR);   \
  if (r < 0) r = -(int64_t)errno;    \
  rt_after_block();                  \
  return r

RT_NOINLINE int64_t rt_fsync(int32_t fd) { RESULT(fsync(fd)); }

#ifdef __APPLE__  // has no fdatasync that works
#define fdatasync fsync
#endif
RT_NOINLINE int64_t rt_fdatasync(int32_t fd) { RESULT(fdatasync(fd)); }

RT_NOINLINE int64_t rt_ftruncate(int32_t fd, int64_t size) { RESULT(ftruncate(fd, size)); }

RT_NOINLINE int64_t rt_seek(int32_t fd, int64_t offset, int64_t whence) { RESULT(lseek(fd, offset, (int)whence)); }

// Maps fd read-only (PROT_READ, MAP_PRIVATE) and reports its size in *n:
// the file size, or 0 for an empty regular file. An empty file is mapped
// for one page as a probe (mmap itself refuses length 0), so unsupported
// files and unreadable descriptors fail here with the real errno instead
// of looking empty. Callers unmapping an empty file must unmap one page:
// munmap rounds its length up to a page, so the std side passes 4096.
// On success *err is 0; on failure *err is -errno and NULL comes back.
// A non-regular file fails with ENODEV, as a direct mmap would report.
RT_NOINLINE void *rt_mmap_ro(int32_t fd, int64_t *n, int64_t *err) {
  *err = 0;
  *n = 0;
  struct stat st;
  rt_before_block();
  int fr;
  do fr = fstat(fd, &st);
  while (fr < 0 && errno == EINTR);
  if (fr < 0) {
    *err = -(int64_t)errno;
    rt_after_block();
    return NULL;
  }
  if (!S_ISREG(st.st_mode)) {
    *err = -ENODEV;
    rt_after_block();
    return NULL;
  }
  int64_t length = (int64_t)st.st_size;
  int64_t maplen = length;
  if (length == 0) {
    long pg = sysconf(_SC_PAGESIZE);
    maplen = pg > 0 ? (int64_t)pg : 4096;
  }
  void *p;
  do p = mmap(NULL, (size_t)maplen, PROT_READ, MAP_PRIVATE, fd, 0);
  while (p == MAP_FAILED && errno == EINTR);
  if (p == MAP_FAILED) {
    *err = -(int64_t)errno;
    p = NULL;
  } else {
    *n = length;
  }
  rt_after_block();
  return p;
}

RT_NOINLINE int64_t rt_munmap(void *p, int64_t length) {
  int r;
  do r = munmap(p, (size_t)length);
  while (r < 0 && errno == EINTR);
  return r < 0 ? -(int64_t)errno : 0;
}

// MADV_SEQUENTIAL is 2 on Linux and macOS alike. Where it is not defined
// there is nothing to advise: report success and do nothing.
RT_NOINLINE int64_t rt_madvise_seq(void *p, int64_t length) {
#ifndef MADV_SEQUENTIAL
  (void)p;
  (void)length;
  return 0;
#else
  rt_before_block();
  int r = madvise(p, (size_t)length, MADV_SEQUENTIAL);
  int64_t out = r < 0 ? -(int64_t)errno : 0;
  rt_after_block();
  return out;
#endif
}
