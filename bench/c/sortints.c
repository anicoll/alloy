#include <stdio.h>
#include <stdlib.h>

static int cmp(const void *a, const void *b) {
    long x = *(const long *)a, y = *(const long *)b;
    return (x > y) - (x < y);
}

int main(void) {
    int n = 10000000;
    long *xs = malloc(n * sizeof *xs), x = 12345;
    for (int i = 0; i < n; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        xs[i] = x;
    }
    qsort(xs, n, sizeof *xs, cmp);
    long check = 0;
    for (int i = 0; i < n; i += 1000) check = (check * 31 + xs[i]) % 1000000007;
    printf("%ld %ld %ld %ld\n", xs[0], xs[n / 2], xs[n - 1], check);
    free(xs);
    return 0;
}
