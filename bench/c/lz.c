#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct { uint8_t *p; long n, cap; } Buf;

static void reserve(Buf *b, long more) {
    if (b->n + more > b->cap) {
        while (b->n + more > b->cap) b->cap = b->cap ? b->cap * 2 : 64;
        b->p = realloc(b->p, b->cap);
    }
}
static void put(Buf *b, uint8_t c) { reserve(b, 1); b->p[b->n++] = c; }
static void puts_(Buf *b, const uint8_t *s, long n) { reserve(b, n); memcpy(b->p + b->n, s, n); b->n += n; }

static int hash4(const uint8_t *b) {
    uint32_t v = b[0] | b[1] << 8 | b[2] << 16 | (uint32_t)b[3] << 24;
    return v * 2654435761u >> 16;
}
static void put_len(Buf *b, long x) {
    for (; x >= 128; x >>= 7) put(b, (x & 127) | 128);
    put(b, x);
}

static Buf compress(const uint8_t *s, long len) {
    Buf out = {0};
    long *table = calloc(65536, sizeof *table), lit = 0, i = 0;
    while (i + 4 <= len) {
        int h = hash4(s + i);
        long c = table[h] - 1;
        table[h] = i + 1;
        if (c >= 0 && i - c < 65536 && s[c] == s[i] && s[c + 1] == s[i + 1] && s[c + 2] == s[i + 2] && s[c + 3] == s[i + 3]) {
            long n = 4;
            while (i + n < len && s[c + n] == s[i + n]) n++;
            put_len(&out, i - lit);
            puts_(&out, s + lit, i - lit);
            put_len(&out, n);
            put_len(&out, i - c);
            i += n;
            lit = i;
        } else i++;
    }
    put_len(&out, len - lit);
    puts_(&out, s + lit, len - lit);
    free(table);
    return out;
}

static long get_len(const uint8_t *s, long *at) {
    long n = 0;
    for (int shift = 0;; shift += 7) {
        uint8_t b = s[(*at)++];
        n |= (long)(b & 127) << shift;
        if (b < 128) return n;
    }
}

static Buf decompress(const uint8_t *s, long len) {
    Buf out = {0};
    long at = 0;
    while (at < len) {
        long n = get_len(s, &at);
        puts_(&out, s + at, n);
        at += n;
        if (at >= len) break;
        long m = get_len(s, &at), start = out.n - get_len(s, &at);
        for (long k = 0; k < m; k++) put(&out, out.p[start + k]);
    }
    return out;
}

int main(void) {
    const char *words[] = {"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta"};
    Buf data = {0};
    long x = 42, size = 0;
    while (data.n < 4000000) {
        x = (x * 1103515245 + 12345) % 2147483648;
        const char *w = words[(x >> 8) % 8];
        puts_(&data, (const uint8_t *)w, strlen(w));
        if ((x >> 12 & 7) == 0) put(&data, x >> 16 & 255);
        put(&data, ' ');
    }
    for (int r = 0; r < 5; r++) {
        Buf packed = compress(data.p, data.n), back = decompress(packed.p, packed.n);
        size += packed.n;
        if (back.n != data.n) return puts("wrong length"), 1;
        for (long i = 0; i < back.n; i++)
            if (back.p[i] != data.p[i]) return puts("wrong byte"), 1;
        free(packed.p);
        free(back.p);
    }
    printf("%ld %ld\n", data.n, size);
    return 0;
}
