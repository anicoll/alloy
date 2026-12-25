#include <stdio.h>
#include <stdlib.h>

static void prefix(const long *xs, long *out, long n) {
    long sum = 0;
    for (long i = 0; i < n; i++) {
        sum += xs[i];
        out[i] = sum;
    }
}

static long total(const long *xs, long n) {
    long sum = 0;
    for (long i = 0; i < n; i++) sum += xs[i];
    return sum;
}

int main(void) {
    long n = 10000;
    long *xs = malloc(n * sizeof *xs), *out = calloc(n, sizeof *out);
    for (long i = 0; i < n; i++) xs[i] = i * 37 % 101;
    long check = 0;
    for (long r = 0; r < 20000; r++) {
        prefix(xs, out, n);
        xs[r % n] += 1;
        check ^= total(out, n);
    }
    printf("%ld\n", check);
    free(xs), free(out);
    return 0;
}
