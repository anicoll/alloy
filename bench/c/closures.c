#include <stdio.h>
#include <stdlib.h>

// The same three passes as the Alloy version, written as loops with the two
// intermediate arrays.
int main(void) {
    long n = 10000, total = 0;
    long *xs = malloc(n * sizeof *xs);
    for (long i = 0; i < n; i++) xs[i] = i * 7919 % 10007;
    for (long r = 0; r < 5000; r++) {
        long k = r % 13, m = 0, sum = 0;
        long *ys = malloc(n * sizeof *ys), *zs = malloc(n * sizeof *zs);
        for (long i = 0; i < n; i++) ys[i] = xs[i] * k + 1;
        for (long i = 0; i < n; i++)
            if ((ys[i] & 1) == 0) zs[m++] = ys[i];
        for (long i = 0; i < m; i++) sum += zs[i];
        total += sum;
        sum = 0;
        for (long i = 0; i < n; i++) sum += xs[i] ^ k;
        total += sum;
        for (long i = 0; i < n; i++)
            if (xs[i] == -k - 1) {
                total++;
                break;
            }
        free(ys), free(zs);
    }
    printf("%ld\n", total);
    free(xs);
    return 0;
}
