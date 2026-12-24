#include <stdio.h>

int main(void) {
    long x = 12345;
    for (int i = 0; i < 3000000; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        printf("%ld\n", x);
        if (i % 4 == 0) printf("%d: %s=%ld\n", i, "key", x >> 16);
    }
    return 0;
}
