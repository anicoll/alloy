#include <algorithm>
#include <cstdio>
#include <string>
#include <vector>

using Table = std::vector<std::vector<long>>;

static long distance(const char *a, long n, const char *b, long m) {
    Table d(n + 1, std::vector<long>(m + 1));
    for (long i = 0; i <= n; i++) d[i][0] = i;
    for (long j = 0; j <= m; j++) d[0][j] = j;
    for (long i = 1; i <= n; i++)
        for (long j = 1; j <= m; j++) {
            long cost = a[i - 1] == b[j - 1] ? 0 : 1;
            d[i][j] = std::min(std::min(d[i - 1][j] + 1, d[i][j - 1] + 1), d[i - 1][j - 1] + cost);
        }
    return d[n][m];
}
static long common(const char *a, long n, const char *b, long m) {
    Table t(n + 1, std::vector<long>(m + 1));
    for (long i = 0; i < n; i++)
        for (long j = 0; j < m; j++) t[i + 1][j + 1] = a[i] == b[j] ? t[i][j] + 1 : std::max(t[i][j + 1], t[i + 1][j]);
    return t[n][m];
}
static long knapsack(const std::vector<long> &weights, const std::vector<long> &values, long room) {
    Table best(weights.size() + 1, std::vector<long>(room + 1));
    for (size_t i = 1; i <= weights.size(); i++)
        for (long w = 0; w <= room; w++) {
            best[i][w] = best[i - 1][w];
            if (weights[i - 1] <= w) best[i][w] = std::max(best[i][w], best[i - 1][w - weights[i - 1]] + values[i - 1]);
        }
    return best[weights.size()][room];
}
static std::string text(int n, long x) {
    std::string s;
    for (int i = 0; i < n; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        s += (char)('a' + (x >> 12) % 6);
    }
    return s;
}

int main() {
    std::string a = text(3000, 1), b = text(3000, 2);
    long total = 0, x = 3;
    for (int r = 0; r < 4; r++)
        total += distance(a.data() + r, a.size() - r, b.data(), b.size()) * 100000 + common(a.data(), a.size(), b.data() + r, b.size() - r);
    std::vector<long> weights, values;
    for (int i = 0; i < 300; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        weights.push_back(5 + (x >> 8) % 60);
        values.push_back(10 + (x >> 16) % 90);
    }
    printf("%ld %ld\n", total, knapsack(weights, values, 20000));
}
