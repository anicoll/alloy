#include <pthread.h>
#include <stdatomic.h>
#include <stdio.h>
#include <unistd.h>

#define SIZE 1600
static long counts[SIZE];
static atomic_int next_row;

static long row(int y) {
    double ci = 2.0 * y / SIZE - 1.0;
    long total = 0;
    for (int x = 0; x < SIZE; x++) {
        double cr = 2.0 * x / SIZE - 1.5, zr = 0, zi = 0;
        int i = 0;
        while (i < 200 && zr * zr + zi * zi <= 4.0) {
            double t = zr * zr - zi * zi + cr;
            zi = 2.0 * zr * zi + ci;
            zr = t;
            i++;
        }
        total += i;
    }
    return total;
}

static void *worker(void *arg) {
    for (;;) {
        int y = atomic_fetch_add(&next_row, 1);
        if (y >= SIZE) return arg;
        counts[y] = row(y);
    }
}

int main(void) {
    int n = sysconf(_SC_NPROCESSORS_ONLN);
    pthread_t t[256];
    if (n > 256) n = 256;
    for (int i = 0; i < n; i++) pthread_create(&t[i], NULL, worker, NULL);
    for (int i = 0; i < n; i++) pthread_join(t[i], NULL);
    long sum = 0;
    for (int i = 0; i < SIZE; i++) sum += counts[i];
    printf("%ld\n", sum);
    return 0;
}
