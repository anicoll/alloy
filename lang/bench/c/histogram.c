#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void histogram(const unsigned char *data, long n, long *counts) {
    for (long i = 0; i < n; i++) counts[data[i]]++;
}

int main(void) {
    long n = 1000000, x = 12345;
    unsigned char *data = malloc(n);
    for (long i = 0; i < n; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        data[i] = x >> 16;
    }
    long *counts = calloc(256, sizeof *counts);
    for (long r = 0; r < 100; r++) {
        histogram(data, n, counts);
        data[r] = r;
    }
    unsigned char *text = malloc(n);
    memcpy(text, data, n);
    long newlines = 0, odd = 0;
    for (long r = 0; r < 200; r++) {
        for (long i = 0; i < n; i++) newlines += text[i] == '\n';
        __asm__ volatile("" : : "r"(text) : "memory");
    }
    for (long r = 0; r < 200; r++)
        for (long i = 0; i < n; i++)
            if (data[i] == (unsigned char)r) odd++;
    long check = 0;
    for (long i = 0; i < 256; i++) check = (check * 31 + counts[i] * i) % 1000000007;
    printf("%ld %ld %ld\n", check, newlines, odd);
    free(data), free(counts), free(text);
    return 0;
}
