// Sockets for std net. All of them are non-blocking; an operation that would
// block parks the task in the netpoller. Results below 0 are -errno, or
// -(DNS_BASE - gai code) for a failed lookup. deadline is on the
// rt_net_deadline clock, 0 for none.
//
// Errors are read in noinline functions only: see io.c.
#include "netpoll.h"
#include <arpa/inet.h>
#include <errno.h>
#include <netdb.h>
#include <netinet/in.h>
#include <netinet/tcp.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#define DNS_BASE 100000
enum { NET_TCP, NET_UNIX, NET_UDP };

int64_t rt_net_deadline(int64_t ns) { return rt_deadline(ns); }

int32_t rt_net_close(int32_t fd) {
  rt_io_forget(fd);
  return close(fd) < 0 ? -EBADF : 0;
}

RT_NOINLINE int64_t rt_net_read(int32_t fd, uint8_t *p, int64_t n, int64_t deadline) {
  for (;;) {
    uint32_t seq = rt_io_seq(fd, 0);
    ssize_t r = recv(fd, p, (size_t)n, 0);
    if (r >= 0) return r;
    if (errno == ENOTSOCK) r = read(fd, p, (size_t)n);
    if (r >= 0) return r;
    if (errno == EINTR) continue;
    if (errno != EAGAIN) return -errno;
    rt_out_flush_waiting();
    int w = rt_io_wait(fd, 0, seq, deadline);
    if (w < 0) return w;
  }
}

// Writes all of a then all of b, in one packet when they fit.
RT_NOINLINE int64_t rt_net_write(int32_t fd, const uint8_t *a, int64_t an, const uint8_t *b,
                                 int64_t bn, int64_t deadline) {
  int64_t total = an + bn, done = 0;
  while (done < total) {
    uint32_t seq = rt_io_seq(fd, 1);
    ssize_t r;
    if (done < an && bn) {
      struct iovec v[2] = {{(void *)(a + done), (size_t)(an - done)}, {(void *)b, (size_t)bn}};
      struct msghdr m = {.msg_iov = v, .msg_iovlen = 2};
      r = sendmsg(fd, &m, OS_NOSIGNAL);
    } else if (done < an) {
      r = send(fd, a + done, (size_t)(an - done), OS_NOSIGNAL);
    } else {
      r = send(fd, b + (done - an), (size_t)(total - done), OS_NOSIGNAL);
    }
    if (r >= 0) {
      done += r;
      continue;
    }
    if (errno == EINTR) continue;
    if (errno != EAGAIN) return -errno;
    int w = rt_io_wait(fd, 1, seq, deadline);
    if (w < 0) return w;
  }
  return total;
}

// ---- addresses ----

// "host:port", "[v6]:port" or ":port" into two strings in buf.
static bool split_addr(const uint8_t *p, int64_t n, char *buf, size_t cap, char **host, char **port) {
  if (n <= 0 || (size_t)n >= cap || memchr(p, 0, (size_t)n)) return false;
  memcpy(buf, p, (size_t)n);
  buf[n] = 0;
  char *colon = strrchr(buf, ':');
  if (!colon) return false;
  *colon = 0;
  *port = colon + 1;
  *host = buf;
  if (buf[0] == '[') {
    if (colon == buf + 1 || colon[-1] != ']') return false;
    colon[-1] = 0;
    *host = buf + 1;
  } else if (strchr(buf, ':')) {
    return false;  // an IPv6 address needs brackets
  }
  if (!**port) return false;
  long v = 0;
  for (char *c = *port; *c; c++) {
    if (*c < '0' || *c > '9' || (v = v * 10 + (*c - '0')) > 65535) return false;
  }
  return true;
}

// getaddrinfo blocks, so names are looked up on a thread of their own. The
// waiting task and the thread share the job; whoever is last frees it.
typedef struct {
  _Atomic int refs;
  _Atomic bool done;
  int efd[2], err, socktype, flags;
  struct addrinfo *res;
  char *host, *port;
  char text[];
} dns_job;

static void job_unref(dns_job *j) {
  if (atomic_fetch_sub(&j->refs, 1) != 1) return;
  if (j->res) freeaddrinfo(j->res);
  os_event_close(j->efd);
  free(j);
}

static int lookup_now(const char *host, const char *port, int socktype, int flags,
                      struct addrinfo **res) {
  struct addrinfo hints = {.ai_family = AF_UNSPEC, .ai_socktype = socktype, .ai_flags = flags};
  int r = getaddrinfo(host && *host ? host : NULL, port, &hints, res);
  if (r == 0) return 0;
  return r == EAI_SYSTEM ? -errno : -(DNS_BASE - r);
}

static void *dns_main(void *arg) {
  dns_job *j = arg;
  j->err = lookup_now(j->host, j->port, j->socktype, j->flags, &j->res);
  atomic_store_explicit(&j->done, true, memory_order_release);
  uint64_t one = 1;
  if (write(j->efd[1], &one, sizeof one) < 0) {
  }
  job_unref(j);
  return NULL;
}

// Frees *res with freeaddrinfo. passive is for listening.
static RT_NOINLINE int resolve(const char *host, const char *port, int socktype, bool passive,
                               int64_t deadline, struct addrinfo **res) {
  int flags = AI_NUMERICSERV | (passive ? AI_PASSIVE : 0);
  int r = lookup_now(host, port, socktype, flags | AI_NUMERICHOST, res);
  if (r != -(DNS_BASE - EAI_NONAME)) return r;
  if (!rt_mt) return lookup_now(host, port, socktype, flags, res);

  size_t hl = strlen(host) + 1, pl = strlen(port) + 1;
  dns_job *j = malloc(sizeof *j + hl + pl);
  if (!j) rt_fatal("out of memory");
  memset(j, 0, sizeof *j);
  j->host = memcpy(j->text, host, hl);
  j->port = memcpy(j->text + hl, port, pl);
  j->socktype = socktype;
  j->flags = flags;
  if (os_event(j->efd) < 0) {
    int e = errno;
    free(j);
    return -e;
  }
  atomic_store(&j->refs, 2);
  pthread_attr_t attr;
  pthread_attr_init(&attr);
  pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
  pthread_t th;
  int ce = pthread_create(&th, &attr, dns_main, j);
  pthread_attr_destroy(&attr);
  if (ce) {
    atomic_store(&j->refs, 1);
    job_unref(j);
    return -ce;
  }
  int out;
  for (;;) {
    uint32_t seq = rt_io_seq(j->efd[0], 0);
    if (atomic_load_explicit(&j->done, memory_order_acquire)) {
      out = j->err;
      *res = j->res;
      j->res = NULL;
      break;
    }
    int w = rt_io_wait(j->efd[0], 0, seq, deadline);
    if (w < 0) {
      out = w;
      break;
    }
  }
  rt_io_forget(j->efd[0]);
  job_unref(j);
  return out;
}

static bool unix_addr(const uint8_t *p, int64_t n, struct sockaddr_un *a, socklen_t *len) {
  if (n <= 0 || (size_t)n >= sizeof a->sun_path || memchr(p, 0, (size_t)n)) return false;
  memset(a, 0, sizeof *a);
  a->sun_family = AF_UNIX;
  memcpy(a->sun_path, p, (size_t)n);
  *len = sizeof *a;
  return true;
}

static char *put_uint(char *p, unsigned n) {
  char b[10];
  int i = 0;
  do b[i++] = (char)('0' + n % 10);
  while (n /= 10);
  while (i) *p++ = b[--i];
  return p;
}

static char *put_ipv4(char *p, const uint8_t *a) {
  for (int i = 0; i < 4; i++) {
    if (i) *p++ = '.';
    p = put_uint(p, a[i]);
  }
  return p;
}

// Not with snprintf: it needs almost 2 KiB of stack, and what a task has touched
// stays resident for as long as it lives. A server asks for the address of
// every connection. (inet_ntop is no better, but only IPv6 needs it here.)
static int64_t format_addr(const struct sockaddr_storage *ss, socklen_t len, uint8_t *out, int64_t cap) {
  char text[sizeof(struct sockaddr_un) + 16], *p = text;
  if (ss->ss_family == AF_INET) {
    const struct sockaddr_in *a = (const void *)ss;
    p = put_ipv4(p, (const uint8_t *)&a->sin_addr);
    *p++ = ':';
    p = put_uint(p, ntohs(a->sin_port));
  } else if (ss->ss_family == AF_INET6) {
    const struct sockaddr_in6 *a = (const void *)ss;
    if (IN6_IS_ADDR_V4MAPPED(&a->sin6_addr)) {
      p = put_ipv4(p, a->sin6_addr.s6_addr + 12);
    } else {
      *p++ = '[';
      inet_ntop(AF_INET6, &a->sin6_addr, p, INET6_ADDRSTRLEN);
      p += strlen(p);
      *p++ = ']';
    }
    *p++ = ':';
    p = put_uint(p, ntohs(a->sin6_port));
  } else if (ss->ss_family == AF_UNIX && len > offsetof(struct sockaddr_un, sun_path)) {
    const struct sockaddr_un *a = (const void *)ss;
    size_t l = strnlen(a->sun_path, len - offsetof(struct sockaddr_un, sun_path));
    if (l > sizeof text) l = sizeof text;  // macOS: a path may be longer than sun_path
    memcpy(p, a->sun_path, l);
    p += l;
  }
  int64_t n = p - text;
  if (n > cap) n = cap;
  memcpy(out, text, (size_t)n);
  return n;
}

// ---- sockets ----

static int new_socket(int family, int type) {
  int fd = os_socket(family, type);
  return fd < 0 ? -errno : fd;
}

static void no_delay(int fd) {
  int one = 1;
  setsockopt(fd, IPPROTO_TCP, TCP_NODELAY, &one, sizeof one);  // fails for unix
}

static RT_NOINLINE int bind_listen(int fd, const struct sockaddr *a, socklen_t len, bool stream) {
  if (bind(fd, a, len) != 0 || (stream && os_listen(fd) != 0)) {
    int e = errno;
    close(fd);
    return -e;
  }
  return fd;
}

RT_NOINLINE int32_t rt_net_listen(int32_t kind, const uint8_t *addr, int64_t n) {
  if (kind == NET_UNIX) {
    struct sockaddr_un a;
    socklen_t len;
    if (!unix_addr(addr, n, &a, &len)) return -EINVAL;
    int fd = new_socket(AF_UNIX, SOCK_STREAM);
    if (fd >= 0) fd = bind_listen(fd, (void *)&a, len, true);
    if (a.sun_path[0]) NOTE('X', a.sun_path, fd >= 0);
    return fd;
  }
  char buf[512], *host, *port;
  if (!split_addr(addr, n, buf, sizeof buf, &host, &port)) return -EINVAL;
  int type = kind == NET_UDP ? SOCK_DGRAM : SOCK_STREAM;
  struct addrinfo *res = NULL, *pick;
  int r = resolve(host, port, type, true, 0, &res);
  if (r < 0) return r;
  // With no host, one IPv6 socket serves both families.
  pick = res;
  if (!*host)
    for (struct addrinfo *i = res; i; i = i->ai_next)
      if (i->ai_family == AF_INET6) {
        pick = i;
        break;
      }
  int fd = -EADDRNOTAVAIL;
  for (int tries = 0; pick && tries < 2; tries++) {
    fd = new_socket(pick->ai_family, type);
    if (fd >= 0) {
      int one = 1, zero = 0;
      if (type == SOCK_STREAM) setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &one, sizeof one);
      if (pick->ai_family == AF_INET6 && !*host)
        setsockopt(fd, IPPROTO_IPV6, IPV6_V6ONLY, &zero, sizeof zero);
      fd = bind_listen(fd, pick->ai_addr, pick->ai_addrlen, type == SOCK_STREAM);
    }
    if (fd >= 0 || pick == res) break;
    pick = res;
  }
  // Port 0 is any free one.
  if (RT_UNLIKELY(rt_note != NULL) && pick && atoi(port) != 0 && (fd >= 0 || fd == -EADDRINUSE)) {
    char at[INET6_ADDRSTRLEN], what[INET6_ADDRSTRLEN + 32];
    bool v6 = pick->ai_family == AF_INET6;
    inet_ntop(pick->ai_family, v6 ? (void *)&((struct sockaddr_in6 *)pick->ai_addr)->sin6_addr
                                  : (void *)&((struct sockaddr_in *)pick->ai_addr)->sin_addr, at, sizeof at);
    snprintf(what, sizeof what, "%s port %d on %s", type == SOCK_STREAM ? "TCP" : "UDP", atoi(port), at);
    rt_note('P', what);
  }
  freeaddrinfo(res);
  return fd;
}

static RT_NOINLINE int finish_connect(int fd, const struct sockaddr *a, socklen_t len, int64_t deadline) {
  for (;;) {
    if (connect(fd, a, len) == 0) return 0;
    if (errno == EINTR || errno == EINPROGRESS || errno == EALREADY) break;
    if (errno == EISCONN) return 0;
    if (errno != EAGAIN) return -errno;
    // A unix listener with a full backlog: try again shortly.
    if (rt_cancelled()) return -ECANCELED;
    if (deadline && rt_timer_clock() >= deadline) return -ETIMEDOUT;
    rt_sleep_ns(1000000);
  }
  for (;;) {
    uint32_t seq = rt_io_seq(fd, 1);
    struct sockaddr_storage peer;
    socklen_t pl = sizeof peer;
    if (getpeername(fd, (void *)&peer, &pl) == 0) return 0;
    int err = 0;
    socklen_t el = sizeof err;
    if (getsockopt(fd, SOL_SOCKET, SO_ERROR, &err, &el) != 0) return -errno;
    if (err) return -err;
    int w = rt_io_wait(fd, 1, seq, deadline);
    if (w < 0) return w;
  }
}

static int connect_to(int family, int type, const struct sockaddr *a, socklen_t len, int64_t deadline) {
  int fd = new_socket(family, type);
  if (fd < 0) return fd;
  int r = finish_connect(fd, a, len, deadline);
  if (r < 0) {
    rt_net_close(fd);
    return r;
  }
  return fd;
}

RT_NOINLINE int32_t rt_net_dial(int32_t kind, const uint8_t *addr, int64_t n, int64_t deadline) {
  if (kind == NET_UNIX) {
    struct sockaddr_un a;
    socklen_t len;
    if (!unix_addr(addr, n, &a, &len)) return -EINVAL;
    return connect_to(AF_UNIX, SOCK_STREAM, (void *)&a, len, deadline);
  }
  char buf[512], *host, *port;
  if (!split_addr(addr, n, buf, sizeof buf, &host, &port)) return -EINVAL;
  int type = kind == NET_UDP ? SOCK_DGRAM : SOCK_STREAM;
  struct addrinfo *res = NULL;
  int r = resolve(host, port, type, false, deadline, &res);
  if (r < 0) return r;
  int fd = -EADDRNOTAVAIL;
  for (struct addrinfo *i = res; i; i = i->ai_next) {
    fd = connect_to(i->ai_family, type, i->ai_addr, i->ai_addrlen, deadline);
    if (fd >= 0 || fd == -ECANCELED || fd == -ETIMEDOUT) break;
  }
  freeaddrinfo(res);
  if (fd >= 0 && type == SOCK_STREAM) no_delay(fd);
  return fd;
}

RT_NOINLINE int32_t rt_net_accept(int32_t fd, int64_t deadline) {
  for (;;) {
    if (rt_cancelled()) return -ECANCELED;  // even with a connection waiting
    uint32_t seq = rt_io_seq(fd, 0);
    int c = os_accept(fd);
    if (c >= 0) {
      no_delay(c);
      return c;
    }
    if (errno == EINTR || errno == ECONNABORTED) continue;
    if (errno != EAGAIN) return -errno;
    rt_out_flush_waiting();
    int w = rt_io_wait(fd, 0, seq, deadline);
    if (w < 0) return w;
  }
}

RT_NOINLINE void rt_net_interrupt(int32_t fd, int32_t on) { rt_io_interrupt(fd, on != 0); }

// how: 0 reading, 1 writing, 2 both.
RT_NOINLINE int32_t rt_net_shutdown(int32_t fd, int32_t how) {
  return shutdown(fd, how) != 0 ? -errno : 0;
}

// Closing fd will reset the connection, so that the peer sees an error and not
// the end of the data.
RT_NOINLINE void rt_net_reset_on_close(int32_t fd) {
  struct linger now = {.l_onoff = 1, .l_linger = 0};
  setsockopt(fd, SOL_SOCKET, SO_LINGER, &now, sizeof now);
}

// Ends accepting: every rt_net_accept, also one that waits, gives -EINVAL.
RT_NOINLINE void rt_net_unlisten(int32_t fd) {
  os_unlisten(fd);
  rt_io_replaced(fd);
}

// Whether an idle connection is still worth reusing: nothing to read and not
// closed by the peer.
RT_NOINLINE bool rt_net_alive(int32_t fd) {
  char c;
  return recv(fd, &c, 1, MSG_PEEK | MSG_DONTWAIT) < 0 && errno == EAGAIN;
}

int64_t rt_net_addr(int32_t fd, int32_t peer, uint8_t *out, int64_t cap) {
  struct sockaddr_storage ss = {0};
  socklen_t len = sizeof ss;
  int r = peer ? getpeername(fd, (void *)&ss, &len) : getsockname(fd, (void *)&ss, &len);
  return r != 0 ? 0 : format_addr(&ss, len, out, cap);
}

RT_NOINLINE int64_t rt_net_recvfrom(int32_t fd, uint8_t *p, int64_t n, uint8_t *addr, int64_t cap,
                                    int64_t *addr_len, int64_t deadline) {
  for (;;) {
    uint32_t seq = rt_io_seq(fd, 0);
    struct sockaddr_storage ss = {0};
    socklen_t len = sizeof ss;
    ssize_t r = recvfrom(fd, p, (size_t)n, 0, (void *)&ss, &len);
    if (r >= 0) {
      *addr_len = format_addr(&ss, len, addr, cap);
      return r;
    }
    if (errno == EINTR) continue;
    if (errno != EAGAIN) return -errno;
    int w = rt_io_wait(fd, 0, seq, deadline);
    if (w < 0) return w;
  }
}

static RT_NOINLINE int64_t send_to(int fd, const uint8_t *p, int64_t n, const struct sockaddr *a,
                                   socklen_t len, int64_t deadline) {
  for (;;) {
    uint32_t seq = rt_io_seq(fd, 1);
    ssize_t r = sendto(fd, p, (size_t)n, OS_NOSIGNAL, a, len);
    if (r >= 0) return r;
    if (errno == EINTR) continue;
    if (errno != EAGAIN) return -errno;
    int w = rt_io_wait(fd, 1, seq, deadline);
    if (w < 0) return w;
  }
}

RT_NOINLINE int64_t rt_net_sendto(int32_t fd, const uint8_t *p, int64_t n, const uint8_t *addr,
                                  int64_t an, int64_t deadline) {
  char buf[512], *host, *port;
  if (!split_addr(addr, an, buf, sizeof buf, &host, &port)) return -EINVAL;
  struct sockaddr_storage self;
  socklen_t sl = sizeof self;
  if (getsockname(fd, (void *)&self, &sl) != 0) return -errno;
  struct addrinfo *res = NULL;
  int r = resolve(host, port, SOCK_DGRAM, false, deadline, &res);
  if (r < 0) return r;
  int64_t out = -EAFNOSUPPORT;
  for (struct addrinfo *i = res; i; i = i->ai_next) {
    if (i->ai_family == self.ss_family) {
      out = send_to(fd, p, n, i->ai_addr, i->ai_addrlen, deadline);
      break;
    }
    if (self.ss_family == AF_INET6 && i->ai_family == AF_INET) {  // a dual-stack socket
      const struct sockaddr_in *v4 = (const void *)i->ai_addr;
      struct sockaddr_in6 m = {.sin6_family = AF_INET6, .sin6_port = v4->sin_port};
      m.sin6_addr.s6_addr[10] = m.sin6_addr.s6_addr[11] = 0xff;
      memcpy(m.sin6_addr.s6_addr + 12, &v4->sin_addr, 4);
      out = send_to(fd, p, n, (void *)&m, sizeof m, deadline);
      break;
    }
  }
  freeaddrinfo(res);
  return out;
}

// The addresses of a name, one per line.
RT_NOINLINE int64_t rt_net_lookup(const uint8_t *host, int64_t hn, uint8_t *out, int64_t cap,
                                  int64_t deadline) {
  char name[512];
  if (hn <= 0 || (size_t)hn >= sizeof name || memchr(host, 0, (size_t)hn)) return -EINVAL;
  memcpy(name, host, (size_t)hn);
  name[hn] = 0;
  struct addrinfo *res = NULL;
  int r = resolve(name, "0", SOCK_STREAM, false, deadline, &res);
  if (r < 0) return r;
  int64_t at = 0;
  for (struct addrinfo *i = res; i; i = i->ai_next) {
    char ip[INET6_ADDRSTRLEN];
    if (getnameinfo(i->ai_addr, i->ai_addrlen, ip, sizeof ip, NULL, 0, NI_NUMERICHOST) != 0) continue;
    int64_t l = (int64_t)strlen(ip);
    if (at + l + 1 > cap) break;
    memcpy(out + at, ip, (size_t)l);
    at += l;
    out[at++] = '\n';
  }
  freeaddrinfo(res);
  return at;
}

// The number of an errors.Kind; error numbers differ between systems.
RT_NOINLINE int32_t rt_error_kind(int32_t err) {
  switch (-err) {
  case ENOENT: return 1;
  case EACCES: case EPERM: return 2;
  case EEXIST: return 3;
  case ETIMEDOUT: return 4;
  case ECANCELED: return 5;
  default: return 0;
  }
}

RT_NOINLINE int64_t rt_net_strerror(int32_t err, uint8_t *buf, int64_t cap) {
  const char *s = NULL;
  if (err <= -DNS_BASE / 2) s = gai_strerror(err + DNS_BASE);
  else if (err == -ETIMEDOUT) s = "i/o timeout";
  else if (err == -ECANCELED) s = "operation cancelled";
  if (!s) return rt_strerror(err, buf, cap);
  int64_t n = (int64_t)strlen(s);
  if (n > cap) n = cap;
  memcpy(buf, s, (size_t)n);
  return n;
}

static void put2(char *p, int n) {
  p[0] = (char)('0' + n / 10);
  p[1] = (char)('0' + n % 10);
}

// "Mon, 02 Jan 2006 15:04:05 GMT", remade at most once a second per thread.
// Writes 29 bytes.
static void date_fill(uint8_t *out) {
  static __thread time_t at;
  static __thread char text[32];
  struct timespec ts;
  clock_gettime(OS_REALTIME_COARSE, &ts);
  if (ts.tv_sec != at || !text[0]) {
    static const char days[] = "SunMonTueWedThuFriSat", months[] = "JanFebMarAprMayJunJulAugSepOctNovDec";
    struct tm tm;
    gmtime_r(&ts.tv_sec, &tm);
    // Not with snprintf, as in format_addr.
    int year = (tm.tm_year + 1900) % 10000;
    memcpy(text, "Day, 00 Mon 0000 00:00:00 GMT", 29);
    memcpy(text, days + 3 * tm.tm_wday, 3);
    put2(text + 5, tm.tm_mday);
    memcpy(text + 8, months + 3 * tm.tm_mon, 3);
    put2(text + 12, year / 100);
    put2(text + 14, year % 100);
    put2(text + 17, tm.tm_hour);
    put2(text + 20, tm.tm_min);
    put2(text + 23, tm.tm_sec);
    at = ts.tv_sec;
  }
  memcpy(out, text, 29);
}
// Noinline: the thread-local must be found again after a task switch.
RT_NOINLINE void rt_http_date(uint8_t *out) { date_fill(out); }
