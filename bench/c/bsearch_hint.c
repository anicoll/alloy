#include <stdio.h>
#include <stdlib.h>

static long find(const long *xs, long n, long want) {
    long lo = 0, hi = n;
    while (lo < hi) {
        long mid = lo + (hi - lo) / 2;
        if (__builtin_unpredictable(xs[mid] < want)) lo = mid + 1;
        else hi = mid;
    }
    return lo;
}

int main(void) {
    long n = 100000, x = 12345, sum = 0;
    long *xs = malloc(n * sizeof *xs);
    for (long i = 0; i < n; i++) xs[i] = i * 3;
    for (long i = 0; i < 5000000; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        sum += find(xs, n, (x >> 8) % 300000);
    }
    printf("%ld\n", sum);
    free(xs);
    return 0;
}
