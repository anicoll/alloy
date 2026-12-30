// File system calls beyond those of io.c. Each returns -errno on failure.
#include "rt_internal.h"
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/stat.h>
#include <unistd.h>

void (*rt_note)(char how, const char *what);

// path_of copies a path into buf, ending it with NUL. NULL if it can't be one.
static const char *path_of(const uint8_t *p, int64_t n, char *buf, size_t size) {
  if (n < 0 || (size_t)n >= size || memchr(p, 0, (size_t)n)) return NULL;
  if (n) memcpy(buf, p, (size_t)n);
  buf[n] = 0;
  return buf;
}
#define PATH(var, p, n)                              \
  char var##_buf[4096];                              \
  const char *var = path_of(p, n, var##_buf, 4096);  \
  if (!var) return -EINVAL

// out: size, mode (Go's bits for type and permissions), modification time in ns.
RT_NOINLINE int64_t rt_stat_full(const uint8_t *path, int64_t len, bool follow, int64_t *out) {
  PATH(s, path, len);
  struct stat st;
  rt_before_block();
  int r = follow ? stat(s, &st) : lstat(s, &st);
  int err = errno;
  rt_after_block();
  NOTE(follow ? 'R' : 'l', s, true);
  if (r < 0) return -(int64_t)err;
  int64_t mode = st.st_mode & 0777;
  if (S_ISDIR(st.st_mode)) mode |= (int64_t)1 << 31;
  if (S_ISLNK(st.st_mode)) mode |= (int64_t)1 << 27;
  if (st.st_mode & S_ISUID) mode |= 1 << 23;
  if (st.st_mode & S_ISGID) mode |= 1 << 22;
  if (S_ISCHR(st.st_mode) || S_ISBLK(st.st_mode)) mode |= (int64_t)1 << 26;
  if (S_ISFIFO(st.st_mode)) mode |= 1 << 25;
  if (S_ISSOCK(st.st_mode)) mode |= 1 << 24;
  if (st.st_mode & S_ISVTX) mode |= 1 << 20;
  out[0] = st.st_size;
  out[1] = mode;
  out[2] = os_mtime_ns(&st);
  return 0;
}

#define RESULT(expr)                              \
  rt_before_block();                              \
  int64_t r = (expr) < 0 ? -(int64_t)errno : 0;   \
  rt_after_block()

RT_NOINLINE int64_t rt_chmod(const uint8_t *path, int64_t len, int64_t mode) {
  PATH(s, path, len);
  RESULT(chmod(s, (mode_t)mode));
  NOTE('W', s, r == 0);
  return r;
}

RT_NOINLINE int64_t rt_chdir(const uint8_t *path, int64_t len) {
  PATH(s, path, len);
  RESULT(chdir(s));
  return r;
}

RT_NOINLINE int64_t rt_symlink(const uint8_t *target, int64_t tlen, const uint8_t *path, int64_t len) {
  PATH(t, target, tlen);
  PATH(s, path, len);
  RESULT(symlink(t, s));
  NOTE('X', s, r == 0);
  return r;
}

RT_NOINLINE int64_t rt_rename(const uint8_t *from, int64_t flen, const uint8_t *to, int64_t tlen) {
  PATH(a, from, flen);
  PATH(b, to, tlen);
  RESULT(rename(a, b));
  NOTE('X', a, r == 0);
  NOTE('X', b, r == 0);
  return r;
}

// These fill buf (4096 bytes) and return the length.
RT_NOINLINE int64_t rt_readlink(const uint8_t *path, int64_t len, uint8_t *buf) {
  PATH(s, path, len);
  ssize_t n = readlink(s, (char *)buf, 4096);
  int err = errno;
  NOTE('l', s, true);
  return n < 0 ? -err : n;
}

RT_NOINLINE int64_t rt_getcwd(uint8_t *buf) {
  if (!getcwd((char *)buf, 4096)) return -errno;
  return (int64_t)strlen((char *)buf);
}

RT_NOINLINE int64_t rt_hostname(uint8_t *buf) {
  if (gethostname((char *)buf, 4095) < 0) return -errno;
  buf[4095] = 0;
  return (int64_t)strlen((char *)buf);
}

int64_t rt_getpid(void) { return getpid(); }

// rt_mktemp makes a new file (returns its descriptor) or directory (returns 0)
// named prefix + random digits + suffix, and writes the name to buf.
RT_NOINLINE int64_t rt_mktemp(const uint8_t *prefix, int64_t plen, const uint8_t *suffix, int64_t slen,
                              bool dir, uint8_t *buf, int64_t *len) {
  if (plen < 0 || slen < 0 || plen + slen > 4000 || memchr(prefix, 0, (size_t)plen) ||
      memchr(suffix, 0, (size_t)slen))
    return -EINVAL;
  uint64_t seed = (uint64_t)rt_mono_ns() ^ ((uint64_t)getpid() << 32) ^ (uintptr_t)buf;
  for (int try = 0; try < 10000; try++) {
    seed = seed * 6364136223846793005u + 1442695040888963407u;
    int n = snprintf((char *)buf, 4096, "%.*s%u%.*s", (int)plen, prefix, (unsigned)(seed >> 32), (int)slen, suffix);
    *len = n;
    rt_before_block();
    int fd = dir ? mkdir((char *)buf, 0700) : open((char *)buf, O_RDWR | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
    int err = errno;
    rt_after_block();
    if (fd >= 0) return fd;
    if (err != EEXIST) return -(int64_t)err;
  }
  return -EEXIST;
}

// rt_copy_fd copies the rest of one file to another.
RT_NOINLINE int64_t rt_copy_fd(int32_t from, int32_t to) {
  int64_t total = 0;
  rt_before_block();
  for (;;) {
    ssize_t n = os_copy(to, from);
    if (n < 0 && (errno == EINVAL || errno == ENOSYS) && total == 0) break;  // not for sendfile
    if (n <= 0) {
      int64_t r = n < 0 ? -(int64_t)errno : total;
      rt_after_block();
      return r;
    }
    total += n;
  }
  char tmp[16384];
  for (;;) {
    ssize_t n = read(from, tmp, sizeof tmp);
    if (n < 0 && errno == EINTR) continue;
    ssize_t done = 0;
    while (n > 0 && done < n) {
      ssize_t w = write(to, tmp + done, (size_t)(n - done));
      if (w < 0 && errno != EINTR) {
        n = -1;
        break;
      }
      if (w > 0) done += w;
    }
    if (n <= 0) {
      int64_t r = n < 0 ? -(int64_t)errno : total;
      rt_after_block();
      return r;
    }
    total += n;
  }
}
