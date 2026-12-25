#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct { double x, y, z; } Point;

static double dist(Point a, Point b) {
    double dx = a.x - b.x, dy = a.y - b.y, dz = a.z - b.z;
    return dx * dx + dy * dy + dz * dz;
}

static long nearest(Point p, const Point *centers, long k) {
    long best = 0;
    double low = dist(p, centers[0]);
    for (long i = 1; i < k; i++) {
        double d = dist(p, centers[i]);
        if (d < low) {
            low = d;
            best = i;
        }
    }
    return best;
}

static uint32_t seed = 7;
static double next(void) {
    seed = seed * 1664525 + 1013904223;
    return (double)(seed >> 12) / 1048576;
}

int main(void) {
    long n = 50000, k = 16, moved = 0;
    Point *points = malloc(n * sizeof *points), *centers = malloc(k * sizeof *centers);
    for (long i = 0; i < n; i++) {
        double x = next(), y = next(), z = next();
        points[i] = (Point){x, y, z};
    }
    memcpy(centers, points, k * sizeof *centers);
    long *group = calloc(n, sizeof *group);
    for (int r = 0; r < 30; r++) {
        Point *sums = calloc(k, sizeof *sums);
        long *counts = calloc(k, sizeof *counts);
        moved = 0;
        for (long i = 0; i < n; i++) {
            Point p = points[i];
            long c = nearest(p, centers, k);
            if (c != group[i]) {
                group[i] = c;
                moved++;
            }
            sums[c].x += p.x;
            sums[c].y += p.y;
            sums[c].z += p.z;
            counts[c]++;
        }
        for (long c = 0; c < k; c++)
            if (counts[c] > 0) {
                double m = (double)counts[c];
                centers[c] = (Point){sums[c].x / m, sums[c].y / m, sums[c].z / m};
            }
        free(sums), free(counts);
    }
    double total = 0;
    for (long i = 0; i < n; i++) total += dist(points[i], centers[group[i]]);
    printf("%ld %.6f\n", moved, total);
    free(points), free(centers), free(group);
    return 0;
}
