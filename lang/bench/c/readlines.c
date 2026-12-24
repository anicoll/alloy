#include <stdio.h>
#include <stdlib.h>
#include <sys/types.h>

int main(void) {
    const char *path = "readlines.tmp";
    FILE *f = fopen(path, "w");
    if (!f) return 1;
    for (int i = 0; i < 2000000; i++) {
        fputs("line of text with some words ", f);
        if (i % 3 == 0) fputs("and then a few more of them", f);
        fputc('\n', f);
    }
    fclose(f);
    long lines = 0, bytes = 0, longest = 0;
    char *line = NULL;
    size_t cap = 0;
    for (int r = 0; r < 5; r++) {
        if (!(f = fopen(path, "r"))) return 1;
        ssize_t n;
        while ((n = getline(&line, &cap, f)) >= 0) {
            if (n > 0 && line[n - 1] == '\n') n--;
            lines++;
            bytes += n;
            if (n > longest) longest = n;
            if (n > 0 && line[0] == 'x') lines++;
        }
        fclose(f);
    }
    free(line);
    remove(path);
    printf("%ld %ld %ld\n", lines, bytes, longest);
    return 0;
}
