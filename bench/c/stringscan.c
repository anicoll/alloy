#define _GNU_SOURCE
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static long index_any(const unsigned char *s, long n, const unsigned char *chars, long m) {
    long best = -1;
    for (long j = 0; j < m; j++) {
        int dup = 0;
        for (long k = 0; k < j; k++) {
            if (chars[k] == chars[j]) {
                dup = 1;
                break;
            }
        }
        if (dup) continue;
        const unsigned char *q = memchr(s, chars[j], (size_t)(best < 0 ? n : best));
        if (q) best = (long)(q - s);
    }
    return best;
}

static long count_byte(const unsigned char *s, long n, unsigned char b) {
    long cnt = 0;
    for (long start = 0; start < n; start += 65535) {
        uint16_t part = 0;
        long end = start + 65535 < n ? start + 65535 : n;
        for (long i = start; i < end; i++) {
            if (s[i] == b) part++;
        }
        cnt += part;
    }
    return cnt;
}

int main(void) {
    const char *piece = "abcdefgh";
    long n = 8L * 550000;
    unsigned char *s = malloc((size_t)n + 1);
    for (long i = 0; i < 550000; i++) memcpy(s + i * 8, piece, 8);
    memcpy(s + n, "q", 1);
    long lib = 0;
    for (int i = 0; i < 400; i++) {
        const unsigned char *q = memrchr(s, 'x', (size_t)n);
        lib += q ? (long)(q - s) : -1;
    }
    long ia = 0;
    for (int i = 0; i < 150; i++) ia += index_any(s, n + 1, (const unsigned char *)"xyzq", 4);
    long cnt = 0;
    for (int i = 0; i < 800; i++) cnt += count_byte(s, n, 'a');
    printf("%ld %ld %ld %ld\n", n, lib, ia, cnt);
    free(s);
    return 0;
}
