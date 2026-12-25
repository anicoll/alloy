#include <algorithm>
#include <cstdint>
#include <cstdio>
#include <string>
#include <vector>

using Big = std::vector<uint32_t>;  // base 10^9, least significant first
constexpr uint32_t BASE = 1000000000;

static Big add(const Big &a, const Big &b) {
    Big out;
    out.reserve(std::max(a.size(), b.size()) + 1);
    uint32_t carry = 0;
    for (size_t i = 0; i < std::max(a.size(), b.size()); i++) {
        uint32_t s = carry;
        if (i < a.size()) s += a[i];
        if (i < b.size()) s += b[i];
        carry = s >= BASE;
        out.push_back(carry ? s - BASE : s);
    }
    if (carry) out.push_back(carry);
    return out;
}
static void scale(Big &a, int k) {
    uint64_t carry = 0;
    for (auto &x : a) {
        uint64_t v = (uint64_t)x * k + carry;
        x = v % BASE;
        carry = v / BASE;
    }
    if (carry) a.push_back(carry);
}
static Big mul(const Big &a, const Big &b) {
    Big out(a.size() + b.size());
    for (size_t i = 0; i < a.size(); i++) {
        uint64_t carry = 0, x = a[i];
        for (size_t j = 0; j < b.size(); j++) {
            uint64_t v = x * b[j] + out[i + j] + carry;
            out[i + j] = v % BASE;
            carry = v / BASE;
        }
        out[i + b.size()] = carry;
    }
    while (out.size() > 1 && out.back() == 0) out.pop_back();
    return out;
}
static std::string text(const Big &a) {
    std::string s = std::to_string(a.back());
    char buf[16];
    for (size_t i = a.size() - 1; i-- > 0;) s.append(buf, snprintf(buf, sizeof buf, "%09u", a[i]));
    return s;
}
static void show(const std::string &s) {
    long n = 0;
    for (char c : s) n += c - '0';
    printf("%zu %ld\n", s.size(), n);
}

int main() {
    Big f{1};
    for (int i = 2; i <= 5000; i++) scale(f, i);
    show(text(f));
    Big a{0}, b{1};
    for (int i = 0; i < 30000; i++) {
        Big c = add(a, b);
        a = std::move(b);
        b = std::move(c);
    }
    show(text(b));
    Big p = mul(f, b);
    for (int i = 0; i < 15; i++) {
        p = mul(f, add(b, p));
        if (p.size() > 3000) p.resize(3000);
    }
    show(text(p));
}
