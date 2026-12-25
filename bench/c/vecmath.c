#include <stdio.h>
#include <stdlib.h>

static double dot(const double *a, const double *b, long n) {
    double sum = 0;
    for (long i = 0; i < n; i++) sum += a[i] * b[i];
    return sum;
}

static float dot32(const float *a, const float *b, long n) {
    float sum = 0;
    for (long i = 0; i < n; i++) sum += a[i] * b[i];
    return sum;
}

static void saxpy(float k, const float *x, float *y, long n) {
    for (long i = 0; i < n; i++) y[i] += k * x[i];
}

int main(void) {
    long n = 4096;
    double *a = calloc(n, sizeof *a), *b = calloc(n, sizeof *b);
    float *x = calloc(n, sizeof *x), *y = calloc(n, sizeof *y);
    for (long i = 0; i < n; i++) {
        a[i] = i % 7;
        b[i] = i % 5;
        x[i] = i % 3;
        y[i] = i % 4;
    }
    double sum = 0;
    for (long r = 0; r < 10000; r++) {
        sum += dot(a, b, n);
        sum += dot32(x, y, n);
        saxpy(0.0009765625f, x, y, n);
        a[r % n] = r % 11;
    }
    printf("%.3f\n", sum);
    free(a), free(b), free(x), free(y);
    return 0;
}
