#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// Decodes like Go: invalid input is U+FFFD of width 1.
static int32_t decode(const unsigned char *s, long i, long n, int *w) {
    uint32_t c = s[i];
    *w = 1;
    if (c < 0x80) return c;
    if (c >= 0xC2 && c < 0xE0 && i + 1 < n && (s[i + 1] & 0xC0) == 0x80) {
        *w = 2;
        return (c & 31) << 6 | (s[i + 1] & 63);
    }
    if (c >= 0xE0 && c < 0xF0 && i + 2 < n && (s[i + 1] & 0xC0) == 0x80 && (s[i + 2] & 0xC0) == 0x80) {
        uint32_t r = (c & 15) << 12 | (s[i + 1] & 63) << 6 | (s[i + 2] & 63);
        if (r >= 0x800 && (r < 0xD800 || r > 0xDFFF)) {
            *w = 3;
            return r;
        }
    }
    if (c >= 0xF0 && c < 0xF5 && i + 3 < n && (s[i + 1] & 0xC0) == 0x80 && (s[i + 2] & 0xC0) == 0x80 &&
        (s[i + 3] & 0xC0) == 0x80) {
        uint32_t r = (c & 7) << 18 | (s[i + 1] & 63) << 12 | (s[i + 2] & 63) << 6 | (s[i + 3] & 63);
        if (r >= 0x10000 && r <= 0x10FFFF) {
            *w = 4;
            return r;
        }
    }
    return 0xFFFD;
}

int main(void) {
    const char *piece = "plain ascii words, then é ü ñ, 日本語 and 🙂. ";
    long m = strlen(piece), n = m * 20000;
    unsigned char *text = malloc(n);
    for (long i = 0; i < 20000; i++) memcpy(text + i * m, piece, m);
    long sum = 0, count = 0;
    for (int r = 0; r < 100; r++) {
        int w;
        for (long i = 0; i < n; i += w) {
            sum += decode(text, i, n, &w) ^ i;
            count++;
        }
    }
    printf("%ld %ld %ld\n", n, count, sum);
    free(text);
    return 0;
}
