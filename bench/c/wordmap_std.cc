// The same program with owned std::string keys and the standard hash map.
#include <algorithm>
#include <cstdio>
#include <string>
#include <unordered_map>
#include <vector>

int main() {
    std::vector<std::string> vocab;
    for (long i = 0; i < 50000; i++) vocab.push_back("word-" + std::to_string(i * 7919 % 100003));
    std::unordered_map<std::string, long> counts;
    long x = 12345;
    for (long i = 0; i < 5000000; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        long r = x >> 8, k = r % 50000;
        if ((r & 1) == 0) k = r % 500;
        counts[vocab[k]]++;
    }
    long best = 0, total = 0;
    for (const auto &w : vocab) {
        auto it = counts.find(w);
        if (it != counts.end()) {
            total += it->second;
            best = std::max(best, it->second);
        }
    }
    std::printf("%zu %ld %ld\n", counts.size(), total, best);
}
