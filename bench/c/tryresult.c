#include <stdio.h>
#include <stdlib.h>
#include <string.h>

// Errors are return codes, values go through a pointer.
static int digit(char c, long *out) {
    if (c < '0' || c > '9') {
        fprintf(stderr, "bad digit %d\n", c);
        return 1;
    }
    *out = c - '0';
    return 0;
}

static int number(const char *s, long at, long n, long *out) {
    long v = 0;
    for (long i = at; i < at + n; i++) {
        long d;
        int err = digit(s[i], &d);
        if (err) return err;
        v = v * 10 + d;
    }
    *out = v;
    return 0;
}

static int triple(const char *s, long at, long *out) {
    long a, b, c;
    int err;
    if ((err = number(s, at, 3, &a))) return err;
    if ((err = number(s, at + 3, 2, &b))) return err;
    if ((err = number(s, at + 5, 4, &c))) return err;
    if (a + b == 123456) return 2;
    *out = a * 31 + b * 7 + c;
    return 0;
}

int main(void) {
    long n = 100000, sum = 0, failed = 0;
    char *text = malloc(n + 1);
    for (long i = 0; i < 10000; i++) memcpy(text + i * 10, "0123456789", 10);
    text[n] = 0;
    for (int r = 0; r < 300; r++) {
        for (long at = 0; at + 9 < n; at += 7) {
            long v;
            if (triple(text, at, &v)) failed++;
            else sum += v;
        }
        __asm__ volatile("" : : "r"(text) : "memory");
    }
    printf("%ld %ld\n", sum, failed);
    free(text);
    return 0;
}
