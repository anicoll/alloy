#include <stdio.h>
#include <stdlib.h>

static double **matrix(long n, long seed) {
    double **m = malloc(n * sizeof *m);
    for (long i = 0; i < n; i++) {
        m[i] = malloc(n * sizeof **m);
        for (long j = 0; j < n; j++) m[i][j] = (double)((i * n + j) * seed % 100) / 10.0;
    }
    return m;
}

static void multiply(double **a, double **b, double **c, long n) {
    for (long i = 0; i < n; i++)
        for (long k = 0; k < n; k++) {
            double x = a[i][k];
            for (long j = 0; j < n; j++) c[i][j] += x * b[k][j];
        }
}

int main(void) {
    long n = 700;
    double **a = matrix(n, 31), **b = matrix(n, 17), **c = matrix(n, 0);
    multiply(a, b, c, n);
    double sum = 0;
    for (long i = 0; i < n; i++)
        for (long j = 0; j < n; j++) sum += c[i][j];
    printf("%.2f\n", sum);
    for (long i = 0; i < n; i++) free(a[i]), free(b[i]), free(c[i]);
    free(a), free(b), free(c);
    return 0;
}
