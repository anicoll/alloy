#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define SLOTS (1 << 17)
typedef struct { const char *key; long count; } Slot;
static Slot table[SLOTS];

static uint64_t hash(const char *s) {
    uint64_t h = 1469598103934665603u;
    for (; *s; s++) h = (h ^ (unsigned char)*s) * 1099511628211u;
    return h;
}

static Slot *find(const char *k) {
    uint64_t i = hash(k) & (SLOTS - 1);
    while (table[i].key && strcmp(table[i].key, k) != 0) i = (i + 1) & (SLOTS - 1);
    return &table[i];
}

int main(void) {
    static char vocab[50000][16];
    for (int i = 0; i < 50000; i++) snprintf(vocab[i], 16, "word-%d", (int)((long)i * 7919 % 100003));
    long x = 12345, distinct = 0;
    for (int i = 0; i < 5000000; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        long r = x >> 8, k = r % 50000;
        if ((r & 1) == 0) k = r % 500;
        Slot *s = find(vocab[k]);
        if (!s->key) {
            s->key = vocab[k];
            distinct++;
        }
        s->count++;
    }
    long total = 0, best = 0;
    for (int i = 0; i < 50000; i++) {
        Slot *s = find(vocab[i]);
        if (s->key) {
            total += s->count;
            if (s->count > best) best = s->count;
        }
    }
    printf("%ld %ld %ld\n", distinct, total, best);
    return 0;
}
