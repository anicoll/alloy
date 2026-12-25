#include <stdio.h>
#include <stdlib.h>

static double *matrix(int n, int seed) {
    double *m = malloc((size_t)n * n * sizeof *m);
    for (long i = 0; i < (long)n * n; i++) m[i] = ((i * seed + 7) % 100) / 10.0;
    return m;
}

static void multiply(const double *restrict a, const double *restrict b, double *restrict c, int n) {
    for (int i = 0; i < n; i++)
        for (int k = 0; k < n; k++) {
            double x = a[i * n + k];
            for (int j = 0; j < n; j++) c[i * n + j] += x * b[k * n + j];
        }
}

int main(void) {
    int n = 800;
    double *a = matrix(n, 31), *b = matrix(n, 17), *c = calloc((size_t)n * n, sizeof *c);
    multiply(a, b, c, n);
    double trace = 0, sum = 0;
    for (int i = 0; i < n; i++) trace += c[i * n + i];
    for (int i = 0; i < n * n; i++) sum += c[i];
    printf("%.2f %.2f\n", trace, sum);
    free(a);
    free(b);
    free(c);
    return 0;
}
