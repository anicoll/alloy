#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

typedef struct {
    long *start;  // where each row begins in cols and vals, and one end
    int32_t *cols;
    double *vals;
} Sparse;

static void times(const Sparse *m, const double *x, double *y, long n) {
    for (long row = 0; row < n; row++) {
        double sum = 0;
        for (long i = m->start[row]; i < m->start[row + 1]; i++) sum += m->vals[i] * x[m->cols[i]];
        y[row] = sum;
    }
}

static Sparse build(long n) {
    Sparse m = {malloc((n + 1) * sizeof(long)), malloc(16 * n * sizeof(int32_t)), malloc(16 * n * sizeof(double))};
    uint32_t seed = 42;
    long used = 0;
    m.start[0] = 0;
    for (long row = 0; row < n; row++) {
        for (long k = 0; k < 1 + row % 16; k++) {
            seed = seed * 1664525 + 1013904223;
            m.cols[used] = (int32_t)(seed % (uint32_t)n);
            m.vals[used++] = (double)((seed >> 8) % 100 + 1) / 100;
        }
        m.start[row + 1] = used;
    }
    return m;
}

static double normalize(double *x, long n) {
    double sum = 0;
    for (long i = 0; i < n; i++) sum += x[i] * x[i];
    double norm = sqrt(sum);
    for (long i = 0; i < n; i++) x[i] /= norm;
    return norm;
}

int main(void) {
    long n = 20000;
    Sparse m = build(n);
    double *x = malloc(n * sizeof *x), *y = calloc(n, sizeof *y), norm = 0;
    for (long i = 0; i < n; i++) x[i] = 1;
    for (int r = 0; r < 500; r++) {
        times(&m, x, y, n);
        norm = normalize(y, n);
        double *t = x;
        x = y;
        y = t;
    }
    printf("%ld %.6f\n", m.start[n], norm);
    free(x), free(y), free(m.start), free(m.cols), free(m.vals);
    return 0;
}
