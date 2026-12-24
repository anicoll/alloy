// A closed-loop HTTP load generator for loopback: C connections spread over T
// threads, each sending one request and waiting for the whole response.
//
//   cc -O2 -pthread loadgen.c -o loadgen
//   ./loadgen PORT PATH CONNECTIONS THREADS SECONDS
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <errno.h>
#include <netinet/tcp.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/epoll.h>
#include <sys/socket.h>
#include <time.h>
#include <unistd.h>

#define BUCKETS 100000  // microseconds
static char request[512];
static size_t request_len;
static int port, per_thread, seconds;

typedef struct {
  int fd;
  size_t have;
  int64_t sent_at;
  char buf[4096];
} conn;

typedef struct {
  uint64_t done, errors, hist[BUCKETS];
} stats;

static int64_t now_us(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return ts.tv_sec * 1000000 + ts.tv_nsec / 1000;
}

static void send_request(conn *c) {
  c->have = 0;
  c->sent_at = now_us();
  if (send(c->fd, request, request_len, MSG_NOSIGNAL) != (ssize_t)request_len) {
    perror("send");
    exit(1);
  }
}

// The length of the response in buf, 0 if it isn't all there.
static size_t complete(conn *c) {
  c->buf[c->have] = 0;
  char *end = strstr(c->buf, "\r\n\r\n");
  if (!end) return 0;
  char *cl = strcasestr(c->buf, "\r\nContent-Length:");
  if (!cl || cl > end) {
    fprintf(stderr, "no Content-Length:\n%s\n", c->buf);
    exit(1);
  }
  size_t total = (size_t)(end + 4 - c->buf) + strtoul(cl + 17, NULL, 10);
  return c->have >= total ? total : 0;
}

static void *run(void *arg) {
  stats *s = arg;
  int ep = epoll_create1(0);
  conn *conns = calloc((size_t)per_thread, sizeof *conns);
  for (int i = 0; i < per_thread; i++) {
    conn *c = &conns[i];
    c->fd = socket(AF_INET, SOCK_STREAM, 0);
    struct sockaddr_in a = {.sin_family = AF_INET, .sin_port = htons((uint16_t)port)};
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(c->fd, (void *)&a, sizeof a) != 0) {
      perror("connect");
      exit(1);
    }
    int one = 1;
    setsockopt(c->fd, IPPROTO_TCP, TCP_NODELAY, &one, sizeof one);
    struct epoll_event e = {.events = EPOLLIN, .data.ptr = c};
    epoll_ctl(ep, EPOLL_CTL_ADD, c->fd, &e);
    send_request(c);
  }
  int64_t end = now_us() + (int64_t)seconds * 1000000;
  struct epoll_event ev[256];
  while (now_us() < end) {
    int n = epoll_wait(ep, ev, 256, 100);
    for (int i = 0; i < n; i++) {
      conn *c = ev[i].data.ptr;
      ssize_t r = recv(c->fd, c->buf + c->have, sizeof c->buf - 1 - c->have, MSG_DONTWAIT);
      if (r <= 0) {
        if (r < 0 && errno == EAGAIN) continue;
        fprintf(stderr, "connection closed\n");
        exit(1);
      }
      c->have += (size_t)r;
      if (!complete(c)) continue;
      if (memcmp(c->buf, "HTTP/1.1 200", 12) != 0) s->errors++;
      int64_t us = now_us() - c->sent_at;
      s->hist[us < BUCKETS ? us : BUCKETS - 1]++;
      s->done++;
      send_request(c);
    }
  }
  return NULL;
}

int main(int argc, char **argv) {
  if (argc != 6) {
    fprintf(stderr, "usage: loadgen PORT PATH CONNECTIONS THREADS SECONDS\n");
    return 2;
  }
  port = atoi(argv[1]);
  int conns = atoi(argv[3]), threads = atoi(argv[4]);
  per_thread = conns / threads;
  seconds = atoi(argv[5]);
  request_len = (size_t)snprintf(request, sizeof request,
                                 "GET %s HTTP/1.1\r\nHost: localhost\r\nUser-Agent: loadgen\r\n\r\n", argv[2]);
  pthread_t th[64];
  stats *st = calloc((size_t)threads, sizeof *st);
  for (int i = 0; i < threads; i++) pthread_create(&th[i], NULL, run, &st[i]);
  uint64_t done = 0, errors = 0;
  static uint64_t hist[BUCKETS];
  for (int i = 0; i < threads; i++) {
    pthread_join(th[i], NULL);
    done += st[i].done;
    errors += st[i].errors;
    for (int k = 0; k < BUCKETS; k++) hist[k] += st[i].hist[k];
  }
  int p50 = -1, p99 = -1;
  uint64_t seen = 0;
  for (int k = 0; k < BUCKETS; k++) {
    seen += hist[k];
    if (p50 < 0 && seen * 2 >= done) p50 = k;
    if (p99 < 0 && seen * 100 >= done * 99) p99 = k;
  }
  printf("%.0f req/s  p50 %d us  p99 %d us  errors %lu\n", (double)done / seconds, p50, p99,
         (unsigned long)errors);
  return 0;
}
