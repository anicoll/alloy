#include <pthread.h>
#include <stdint.h>
#include <stdio.h>

static void *work(void *arg) {
    long s = (long)(intptr_t)arg;
    for (int i = 0; i < 100; i++) s = (s * 31 + i) % 1000003;
    return (void *)(intptr_t)s;
}

/* One OS thread per task: C has no lighter task built in. */
int main(void) {
    long total = 0;
    pthread_t t[1000];
    for (int round = 0; round < 100; round++) {
        for (int i = 0; i < 1000; i++) pthread_create(&t[i], NULL, work, (void *)(intptr_t)(round * 1000 + i));
        for (int i = 0; i < 1000; i++) {
            void *r;
            pthread_join(t[i], &r);
            total += (long)(intptr_t)r;
        }
    }
    printf("%ld\n", total);
    return 0;
}
