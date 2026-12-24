#include <math.h>
#include <stdio.h>

#define SOLAR_MASS (4.0 * M_PI * M_PI)
#define DAYS 365.24

typedef struct { double x, y, z, vx, vy, vz, mass; } Body;

static Body bodies[5] = {
    {0, 0, 0, 0, 0, 0, SOLAR_MASS},
    {4.84143144246472090230, -1.16032004402742838820, -0.10362204447112311047,
     0.00166007664274403694 * DAYS, 0.00769901118419740425 * DAYS, -0.00006904600169720630 * DAYS, 0.00095479193824244 * SOLAR_MASS},
    {8.34336671824457987, 4.12479856412430479, -0.40352341711438151,
     -0.00276742510726862411 * DAYS, 0.00499852801234917238 * DAYS, 0.00002304172975737639 * DAYS, 0.00028588598066613 * SOLAR_MASS},
    {12.894369562139131, -15.111151401698631, -0.22330757889265573,
     0.00296460137564761618 * DAYS, 0.00237847173959480950 * DAYS, -0.00002965895685402375 * DAYS, 0.00004366244043351 * SOLAR_MASS},
    {15.379697114850917, -25.919314609987964, 0.17925877295037118,
     0.00268067772490389322 * DAYS, 0.00162824170038242295 * DAYS, -0.00009515922545197159 * DAYS, 0.00005151389020466 * SOLAR_MASS},
};

static void advance(double dt) {
    for (int i = 0; i < 5; i++) {
        Body b = bodies[i];
        for (int j = i + 1; j < 5; j++) {
            double dx = b.x - bodies[j].x, dy = b.y - bodies[j].y, dz = b.z - bodies[j].z;
            double d2 = dx * dx + dy * dy + dz * dz;
            double mag = dt / (d2 * sqrt(d2));
            double mj = bodies[j].mass;
            b.vx -= dx * mj * mag;
            b.vy -= dy * mj * mag;
            b.vz -= dz * mj * mag;
            bodies[j].vx += dx * b.mass * mag;
            bodies[j].vy += dy * b.mass * mag;
            bodies[j].vz += dz * b.mass * mag;
        }
        b.x += dt * b.vx;
        b.y += dt * b.vy;
        b.z += dt * b.vz;
        bodies[i] = b;
    }
}

static double energy(void) {
    double e = 0.0;
    for (int i = 0; i < 5; i++) {
        Body b = bodies[i];
        e += 0.5 * b.mass * (b.vx * b.vx + b.vy * b.vy + b.vz * b.vz);
        for (int j = i + 1; j < 5; j++) {
            double dx = b.x - bodies[j].x, dy = b.y - bodies[j].y, dz = b.z - bodies[j].z;
            e -= (b.mass * bodies[j].mass) / sqrt(dx * dx + dy * dy + dz * dz);
        }
    }
    return e;
}

int main(void) {
    double px = 0, py = 0, pz = 0;
    for (int i = 0; i < 5; i++) {
        px += bodies[i].vx * bodies[i].mass;
        py += bodies[i].vy * bodies[i].mass;
        pz += bodies[i].vz * bodies[i].mass;
    }
    bodies[0].vx = -px / SOLAR_MASS;
    bodies[0].vy = -py / SOLAR_MASS;
    bodies[0].vz = -pz / SOLAR_MASS;
    printf("%.9f\n", energy());
    for (int i = 0; i < 5000000; i++) advance(0.01);
    printf("%.9f\n", energy());
    return 0;
}
