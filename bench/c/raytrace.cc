#include <cmath>
#include <cstdio>
#include <memory>
#include <optional>
#include <vector>

struct Vec {
    double x, y, z;
    Vec add(Vec b) const { return {x + b.x, y + b.y, z + b.z}; }
    Vec sub(Vec b) const { return {x - b.x, y - b.y, z - b.z}; }
    Vec scale(double k) const { return {x * k, y * k, z * k}; }
    double dot(Vec b) const { return x * b.x + y * b.y + z * b.z; }
    Vec unit() const { return scale(1.0 / std::sqrt(dot(*this))); }
};
struct Ray { Vec from, dir; };
struct Hit { double t; Vec normal; double shine; Vec colour; };

struct Shape {
    virtual ~Shape() = default;
    virtual std::optional<Hit> hit(const Ray &r) const = 0;
};
struct Sphere : Shape {
    Vec centre; double radius; Vec colour; double shine;
    Sphere(Vec c, double r, Vec col, double s) : centre(c), radius(r), colour(col), shine(s) {}
    std::optional<Hit> hit(const Ray &r) const override {
        Vec oc = r.from.sub(centre);
        double b = oc.dot(r.dir), d = b * b - oc.dot(oc) + radius * radius;
        if (d < 0) return std::nullopt;
        double root = std::sqrt(d), t = -b - root;
        if (t < 0.0001) t = -b + root;
        if (t < 0.0001) return std::nullopt;
        Vec p = r.from.add(r.dir.scale(t));
        return Hit{t, p.sub(centre).scale(1.0 / radius), shine, colour};
    }
};
struct Floor : Shape {
    double height;
    explicit Floor(double h) : height(h) {}
    std::optional<Hit> hit(const Ray &r) const override {
        if (r.dir.y > -0.0001) return std::nullopt;
        double t = (height - r.from.y) / r.dir.y;
        if (t < 0.0001) return std::nullopt;
        Vec p = r.from.add(r.dir.scale(t));
        double k = (((long)std::floor(p.x) + (long)std::floor(p.z)) & 1) == 0 ? 0.2 : 0.9;
        return Hit{t, {0, 1, 0}, 0.1, {k, k, k}};
    }
};
using Scene = std::vector<std::unique_ptr<Shape>>;

static std::optional<Hit> nearest(const Scene &scene, const Ray &r) {
    std::optional<Hit> best;
    double limit = 1e30;
    for (auto &s : scene)
        if (auto h = s->hit(r); h && h->t < limit) {
            limit = h->t;
            best = h;
        }
    return best;
}
static Vec trace(const Scene &scene, const Ray &r, int depth) {
    Vec light = Vec{0.5, 0.8, -0.6}.unit();
    if (auto h = nearest(scene, r)) {
        Vec p = r.from.add(r.dir.scale(h->t));
        double bright = 0.1;
        if (!nearest(scene, {p, light})) bright += std::fmax(0.0, h->normal.dot(light)) * 0.9;
        Vec c = h->colour.scale(bright);
        if (depth > 0 && h->shine > 0) {
            Vec mirror = r.dir.sub(h->normal.scale(2.0 * r.dir.dot(h->normal)));
            c = c.scale(1.0 - h->shine).add(trace(scene, {p, mirror}, depth - 1).scale(h->shine));
        }
        return c;
    }
    return Vec{0.4, 0.6, 0.9}.scale(0.5 + 0.5 * r.dir.y);
}

int main() {
    Scene scene;
    scene.push_back(std::make_unique<Floor>(-1.0));
    for (int i = 0; i < 8; i++) {
        double a = i;
        scene.push_back(std::make_unique<Sphere>(Vec{a * 0.9 - 3.0, std::sin(a) * 0.5, 3.0 + std::cos(a)}, 0.5, Vec{0.2 + a * 0.1, 0.9 - a * 0.1, 0.5}, 0.3));
    }
    int w = 480, h = 320;
    Vec total{0, 0, 0};
    for (int y = 0; y < h; y++)
        for (int x = 0; x < w; x++) {
            Vec dir = Vec{(x - w / 2.0) / h, (h / 2.0 - y) / h, 1.0}.unit();
            total = total.add(trace(scene, {{0, 0, -1}, dir}, 4));
        }
    printf("%.1f %.1f %.1f\n", total.x / 1000, total.y / 1000, total.z / 1000);
}
