#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct { long id; char *name; size_t name_len; long score; } Item;

static long number(const char *s, size_t *pos) {
    long v = 0;
    while (s[*pos] >= '0' && s[*pos] <= '9') v = v * 10 + (s[(*pos)++] - '0');
    return v;
}

/* Returns the start of the string at *pos and its length. */
static const char *text(const char *s, size_t *pos, size_t *len) {
    size_t start = ++*pos;
    while (s[*pos] != '"') ++*pos;
    *len = *pos - start;
    ++*pos;
    return s + start;
}

static Item *parse(const char *s, size_t *count) {
    size_t n = 0, cap = 0, pos = 1;
    Item *items = NULL;
    while (s[pos] == '{') {
        pos++;
        Item it = {0};
        while (s[pos] == '"') {
            size_t klen, vlen;
            const char *key = text(s, &pos, &klen);
            pos++;
            if (klen == 2 && memcmp(key, "id", 2) == 0) {
                it.id = number(s, &pos);
            } else if (klen == 4 && memcmp(key, "name", 4) == 0) {
                const char *v = text(s, &pos, &vlen);
                it.name = malloc(vlen);
                memcpy(it.name, v, vlen);
                it.name_len = vlen;
            } else {
                it.score = number(s, &pos);
            }
            if (s[pos] == ',') pos++;
        }
        if (n == cap) {
            cap = cap ? cap * 2 : 4;
            items = realloc(items, cap * sizeof *items);
        }
        items[n++] = it;
        pos++;
        if (s[pos] == ',') pos++;
    }
    *count = n;
    return items;
}

int main(void) {
    int n = 100000;
    char *doc = malloc((size_t)n * 64 + 8), *p = doc;
    *p++ = '[';
    for (long i = 0; i < n; i++)
        p += sprintf(p, "%s{\"id\":%ld,\"name\":\"item%ld\",\"score\":%ld}", i ? "," : "", i, i * 37 % 1000, i * 7919 % 10007);
    *p++ = ']';
    *p = 0;
    long total = 0;
    for (int round = 0; round < 10; round++) {
        size_t count;
        Item *items = parse(doc, &count);
        for (size_t i = 0; i < count; i++) {
            total += items[i].id + items[i].score + (long)items[i].name_len;
            free(items[i].name);
        }
        free(items);
    }
    printf("%zu %ld\n", (size_t)(p - doc), total);
    free(doc);
    return 0;
}
