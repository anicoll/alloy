#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>

int main(void) {
    int n = 20000000;
    long total = 0;
    for (int r = 0; r < 3; r++) {
        bool *composite = calloc(n + 1, 1);
        int count = 0, last = 0;
        for (long i = 2; i <= n; i++) {
            if (composite[i]) continue;
            count++;
            last = i;
            for (long j = i * i; j <= n; j += i) composite[j] = true;
        }
        printf("%d %d\n", count, last);
        total += count;
        free(composite);
    }
    printf("%ld\n", total);
    return 0;
}
