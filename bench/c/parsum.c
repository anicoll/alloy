#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>

typedef struct { const long *xs; long n, sum; } Part;

static void *part(void *p) {
    Part *a = p;
    const long *xs = a->xs;
    long n = a->n, sum = 0;
    for (long i = 0; i < n; i++) sum += xs[i] * xs[i];
    a->sum = sum;
    return NULL;
}

int main(void) {
    long n = 20000000, total = 0;
    long *xs = malloc(n * sizeof *xs);
    for (long i = 0; i < n; i++) xs[i] = i & 1023;
    for (int r = 0; r < 20; r++) {
        Part p[4];
        pthread_t t[4];
        for (int k = 0; k < 4; k++) {
            p[k] = (Part){xs + n / 4 * k, n / 4, 0};
            pthread_create(&t[k], NULL, part, &p[k]);
        }
        for (int k = 0; k < 4; k++) {
            pthread_join(t[k], NULL);
            total += p[k].sum;
        }
    }
    printf("%ld\n", total);
    free(xs);
    return 0;
}
