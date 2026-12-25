#include <cstdio>
#include <vector>

struct Edge { long to, cost; };
struct Item { long dist, node; };

struct Heap {
    std::vector<Item> v;
    void push(Item x) {
        v.push_back(x);
        for (size_t i = v.size() - 1; i > 0;) {
            size_t up = (i - 1) / 2;
            if (v[up].dist <= v[i].dist) break;
            std::swap(v[up], v[i]);
            i = up;
        }
    }
    bool pop(Item &top) {
        if (v.empty()) return false;
        top = v[0];
        Item last = v.back();
        v.pop_back();
        if (v.empty()) return true;
        v[0] = last;
        for (size_t i = 0;;) {
            size_t kid = 2 * i + 1;
            if (kid >= v.size()) break;
            if (kid + 1 < v.size() && v[kid + 1].dist < v[kid].dist) kid++;
            if (v[i].dist <= v[kid].dist) break;
            std::swap(v[i], v[kid]);
            i = kid;
        }
        return true;
    }
};

static std::vector<long> shortest(const std::vector<std::vector<Edge>> &g, long from) {
    std::vector<long> dist(g.size(), 1L << 60);
    dist[from] = 0;
    Heap h;
    h.push({0, from});
    for (Item it; h.pop(it);) {
        if (it.dist > dist[it.node]) continue;
        for (const Edge &e : g[it.node]) {
            long d = it.dist + e.cost;
            if (d < dist[e.to]) {
                dist[e.to] = d;
                h.push({d, e.to});
            }
        }
    }
    return dist;
}

int main() {
    long n = 50000, x = 1, sum = 0;
    std::vector<std::vector<Edge>> g(n);
    for (long i = 0; i < n * 5; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        long a = x >> 8;
        x = (x * 1103515245 + 12345) % 2147483648;
        long b = x >> 8;
        g[a % n].push_back({b % n, 1 + a % 97});
    }
    for (long s = 0; s < 10; s++)
        for (long d : shortest(g, s * 37))
            if (d < 1L << 60) sum += d;
    printf("%ld\n", sum);
}
