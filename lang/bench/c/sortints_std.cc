// std::sort inlines its comparison, as Alloy's sort does. qsort can't.
#include <algorithm>
#include <cstdio>
#include <vector>

int main() {
    int n = 10000000;
    std::vector<long> xs(n);
    long x = 12345;
    for (int i = 0; i < n; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        xs[i] = x;
    }
    std::sort(xs.begin(), xs.end());
    long check = 0;
    for (int i = 0; i < n; i += 1000) check = (check * 31 + xs[i]) % 1000000007;
    std::printf("%ld %ld %ld %ld\n", xs[0], xs[n / 2], xs[n - 1], check);
}
