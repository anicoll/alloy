#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>

typedef struct {
    double x, y, z, vx, vy, vz;
    long id;
    bool alive;
} Particle;

static void step(Particle *ps, long n, double dt) {
    for (long i = 0; i < n; i++) {
        if (ps[i].alive) {
            ps[i].x += ps[i].vx * dt;
            ps[i].y += ps[i].vy * dt;
            ps[i].z += ps[i].vz * dt;
        }
    }
}

static double energy(const Particle *ps, long n) {
    double e = 0;
    for (long i = 0; i < n; i++) e += ps[i].vx * ps[i].vx + ps[i].vy * ps[i].vy + ps[i].vz * ps[i].vz;
    return e;
}

static long ids(const Particle *ps, long n) {
    long sum = 0;
    for (long i = 0; i < n; i++)
        if (ps[i].alive) sum += ps[i].id;
    return sum;
}

int main(void) {
    long n = 10000, m = 0;
    Particle *ps = malloc(n * sizeof *ps);
    for (long i = 0; i < n; i++) {
        double f = i % 17;
        ps[i] = (Particle){f, f, f, f / 3.0, f / 5.0, f / 7.0, i, i % 5 != 0};
    }
    double e = 0;
    for (int r = 0; r < 4000; r++) {
        step(ps, n, 0.01);
        e += energy(ps, n);
        m += ids(ps, n);
    }
    printf("%.6f %.6f %ld\n", ps[16].x, e, m);
    free(ps);
    return 0;
}
