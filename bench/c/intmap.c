#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

// Open addressing with linear probing and growth at half full. A stored key is
// the key plus one, so that 0 marks an empty slot.
typedef struct { long key, val; } Slot;
typedef struct { Slot *slots; long cap, n; } Map;

static uint64_t hash(long k) {
    uint64_t h = (uint64_t)k * 0x9E3779B97F4A7C15u;
    return h ^ h >> 32;
}

static Slot *find(const Map *m, long k) {
    long i = hash(k) & (m->cap - 1);
    while (m->slots[i].key && m->slots[i].key != k + 1) i = (i + 1) & (m->cap - 1);
    return &m->slots[i];
}

static long *entry(Map *m, long k) {
    Slot *s = m->cap ? find(m, k) : NULL;
    if (s && s->key) return &s->val;
    if (m->n * 2 >= m->cap) {
        Map old = *m;
        m->cap = old.cap ? old.cap * 2 : 16;
        m->slots = calloc(m->cap, sizeof *m->slots);
        for (long i = 0; i < old.cap; i++)
            if (old.slots[i].key) *find(m, old.slots[i].key - 1) = old.slots[i];
        free(old.slots);
        s = find(m, k);
    }
    s->key = k + 1;
    m->n++;
    return &s->val;
}

int main(void) {
    long x = 12345, hits = 0, sum = 0;
    Map m = {0};
    for (long i = 0; i < 5000000; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        *entry(&m, (x >> 8) % 100000) += i;
    }
    for (long i = 0; i < 5000000; i++) {
        Slot *s = find(&m, i % 200000);
        if (s->key) {
            hits++;
            sum ^= s->val;
        }
    }
    printf("%ld %ld %ld\n", m.n, hits, sum);
    free(m.slots);
    return 0;
}
