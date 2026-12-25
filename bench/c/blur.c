#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

typedef struct { long w, h; uint8_t *px; } Image;

static long at(const Image *img, long x, long y) { return img->px[y * img->w + x]; }

static void blur(const Image *src, Image *dst) {
    for (long y = 1; y < src->h - 1; y++)
        for (long x = 1; x < src->w - 1; x++) {
            long sum = at(src, x - 1, y - 1) + at(src, x, y - 1) + at(src, x + 1, y - 1) +
                       at(src, x - 1, y) + at(src, x, y) + at(src, x + 1, y) +
                       at(src, x - 1, y + 1) + at(src, x, y + 1) + at(src, x + 1, y + 1);
            dst->px[y * dst->w + x] = (uint8_t)(sum / 9);
        }
}

static void edges(const Image *src, Image *dst) {
    for (long y = 1; y < src->h - 1; y++)
        for (long x = 1; x < src->w - 1; x++) {
            long dx = labs(at(src, x + 1, y) - at(src, x - 1, y));
            long dy = labs(at(src, x, y + 1) - at(src, x, y - 1));
            dst->px[y * dst->w + x] = (uint8_t)(dx + dy < 255 ? dx + dy : 255);
        }
}

int main(void) {
    long w = 1280, h = 720;
    Image a = {w, h, calloc(w, h)}, b = {w, h, calloc(w, h)};
    for (long y = 0; y < h; y++)
        for (long x = 0; x < w; x++) a.px[y * w + x] = (uint8_t)((x * x + y * y * 3) >> 5);
    for (int r = 0; r < 60; r++) {
        blur(&a, &b);
        blur(&b, &a);
    }
    edges(&a, &b);
    long sum = 0;
    for (long i = 0; i < w * h; i++) sum += b.px[i];
    printf("%ld %ld\n", sum, at(&a, w / 2, h / 2));
    free(a.px), free(b.px);
    return 0;
}
