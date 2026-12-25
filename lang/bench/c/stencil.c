#include <stdio.h>
#include <stdlib.h>

typedef struct { long w, h; double *cells; } Grid;

static void step(const Grid *from, Grid *to) {
    long w = from->w;
    for (long y = 1; y < from->h - 1; y++)
        for (long x = 1; x < w - 1; x++) {
            long i = y * w + x;
            to->cells[i] = 0.25 * (from->cells[i - 1] + from->cells[i + 1] + from->cells[i - w] + from->cells[i + w]);
        }
}

static void blur(const double *row, double *out, long n) {
    for (long i = 1; i < n - 1; i++) out[i] = (row[i - 1] + row[i] + row[i + 1]) / 3.0;
}

int main(void) {
    long w = 512, h = 512;
    Grid a = {w, h, calloc(w * h, 8)}, b = {w, h, calloc(w * h, 8)};
    for (long i = 0; i < w; i++) a.cells[i] = b.cells[i] = 100.0;
    for (int r = 0; r < 500; r++) step(&a, &b), step(&b, &a);
    double *out = calloc(w, 8), sum = 0;
    for (long r = 0; r < 100000; r++) {
        blur(a.cells + r % h * w, out, w);
        sum += out[r % w];
    }
    printf("%.6f %.6f\n", a.cells[w * 5 + 7], sum);
    free(a.cells), free(b.cells), free(out);
    return 0;
}
