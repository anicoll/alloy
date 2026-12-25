#include <pthread.h>
#include <stdbool.h>
#include <stdio.h>

typedef struct {
    pthread_mutex_t m;
    pthread_cond_t c;
    long value;
    bool full, closed;
} Chan;

#define CHAN {PTHREAD_MUTEX_INITIALIZER, PTHREAD_COND_INITIALIZER, 0, false, false}
static Chan ping = CHAN, back = CHAN;

static void send(Chan *c, long v) {
    pthread_mutex_lock(&c->m);
    while (c->full) pthread_cond_wait(&c->c, &c->m);
    c->value = v;
    c->full = true;
    pthread_cond_signal(&c->c);
    pthread_mutex_unlock(&c->m);
}

static bool recv(Chan *c, long *v) {
    pthread_mutex_lock(&c->m);
    while (!c->full && !c->closed) pthread_cond_wait(&c->c, &c->m);
    bool ok = c->full;
    if (ok) {
        *v = c->value;
        c->full = false;
        pthread_cond_signal(&c->c);
    }
    pthread_mutex_unlock(&c->m);
    return ok;
}

static void *pong(void *arg) {
    long v;
    while (recv(&ping, &v)) send(&back, v + 1);
    return arg;
}

int main(void) {
    pthread_t t;
    pthread_create(&t, NULL, pong, NULL);
    long total = 0, v;
    for (long i = 0; i < 200000; i++) {
        send(&ping, i);
        recv(&back, &v);
        total += v;
    }
    pthread_mutex_lock(&ping.m);
    ping.closed = true;
    pthread_cond_signal(&ping.c);
    pthread_mutex_unlock(&ping.m);
    pthread_join(t, NULL);
    printf("%ld\n", total);
    return 0;
}
