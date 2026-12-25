#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct { char *p; size_t len, cap; } Buf;

static void put(Buf *b, const char *s, size_t n) {
    if (b->len + n > b->cap) {
        while (b->len + n > b->cap) b->cap = b->cap ? b->cap * 2 : 64;
        b->p = realloc(b->p, b->cap);
    }
    memcpy(b->p + b->len, s, n);
    b->len += n;
}

int main(void) {
    long check = 0;
    for (int round = 0; round < 5; round++) {
        Buf b = {0}, t = {0};
        for (int i = 0; i < 500000; i++) {
            char tmp[24];
            int n = 24, v = i + round;
            do {
                tmp[--n] = '0' + v % 10;
                v /= 10;
            } while (v);
            put(&b, tmp + n, 24 - n);
            put(&b, ",", 1);
        }
        for (size_t i = 0; i < b.len; i++) check = (check * 31 + (unsigned char)b.p[i]) % 1000000007;
        for (int i = 0; i < 100000; i++) put(&t, "ab", 2);
        printf("%zu %zu %ld\n", b.len, t.len, check);
        free(b.p);
        free(t.p);
    }
    return 0;
}
