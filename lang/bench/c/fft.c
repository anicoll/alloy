#include <math.h>
#include <stdio.h>
#include <stdlib.h>

typedef struct { double re, im; } Complex;

static Complex plus(Complex a, Complex b) { return (Complex){a.re + b.re, a.im + b.im}; }
static Complex minus(Complex a, Complex b) { return (Complex){a.re - b.re, a.im - b.im}; }
static Complex times(Complex a, Complex b) {
    return (Complex){a.re * b.re - a.im * b.im, a.re * b.im + a.im * b.re};
}

static Complex *roots(long n, double sign) {
    Complex *w = malloc(n / 2 * sizeof *w);
    for (long i = 0; i < n / 2; i++) {
        double angle = sign * 2 * M_PI * (double)i / (double)n;
        w[i] = (Complex){cos(angle), sin(angle)};
    }
    return w;
}

static void fft(Complex *xs, long n, const Complex *w) {
    long j = 0;
    for (long i = 1; i < n; i++) {
        long bit = n >> 1;
        while (j & bit) {
            j ^= bit;
            bit >>= 1;
        }
        j |= bit;
        if (i < j) {
            Complex t = xs[i];
            xs[i] = xs[j];
            xs[j] = t;
        }
    }
    for (long size = 2; size <= n; size *= 2) {
        long half = size / 2, step = n / size;
        for (long start = 0; start < n; start += size)
            for (long k = 0; k < half; k++) {
                Complex a = xs[start + k];
                Complex b = times(xs[start + k + half], w[k * step]);
                xs[start + k] = plus(a, b);
                xs[start + k + half] = minus(a, b);
            }
    }
}

int main(void) {
    long n = 1 << 14;
    Complex *xs = malloc(n * sizeof *xs);
    for (long i = 0; i < n; i++) xs[i] = (Complex){(double)(i * 7919 % 1000) / 1000, 0};
    Complex *forward = roots(n, -1), *back = roots(n, 1);
    for (int r = 0; r < 100; r++) {
        fft(xs, n, forward);
        fft(xs, n, back);
        for (long i = 0; i < n; i++) {
            xs[i].re /= (double)n;
            xs[i].im /= (double)n;
        }
    }
    double sum = 0;
    for (long i = 0; i < n; i++) sum += xs[i].re * (double)(i % 10);
    printf("%.6f\n", sum);
    free(xs), free(forward), free(back);
    return 0;
}
