#include <algorithm>
#include <cstdio>
#include <cstdlib>
#include <map>
#include <string>
#include <string_view>
#include <unordered_map>
#include <vector>
#include <charconv>

struct Row { std::string name, city, category; double amount; };

static std::vector<std::string> fields(std::string_view line) {
    std::vector<std::string> out;
    std::string cur;
    bool quoted = false;
    for (char c : line) {
        if (c == '"') quoted = !quoted;
        else if (c == ',' && !quoted) {
            out.push_back(std::move(cur));
            cur.clear();
        } else cur += c;
    }
    out.push_back(std::move(cur));
    return out;
}

static std::vector<Row> parse(std::string_view text) {
    std::vector<Row> rows;
    std::vector<std::string_view> lines;
    for (size_t at; (at = text.find('\n')) != text.npos; text.remove_prefix(at + 1)) lines.push_back(text.substr(0, at));
    lines.push_back(text);
    for (size_t n = 1; n < lines.size(); n++) {
        if (lines[n].empty()) continue;
        auto f = fields(lines[n]);
        if (f.size() != 4) exit(1);
        std::string city = f[1];
        for (char &c : city) c = c >= 'a' && c <= 'z' ? c - 32 : c;
        double v = 0;
        std::from_chars(f[3].data(), f[3].data() + f[3].size(), v);
        rows.push_back({f[0], city, f[2], v});
    }
    return rows;
}

static std::string generate(int n) {
    const char *cities[] = {"Adelaide", "Berlin", "Cape Town", "Dublin", "Edinburgh", "Fukuoka"};
    const char *kinds[] = {"books", "\"food, drink\"", "tools", "toys"};
    std::string b = "name,city,category,amount\n";
    long x = 5;
    char buf[128];
    for (int i = 0; i < n; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        b.append(buf, snprintf(buf, sizeof buf, "customer %ld,%s,%s,%ld.%02ld\n", x >> 8 & 4095, cities[(x >> 9) % 6], kinds[x >> 15 & 3], x >> 18 & 511, (x >> 5) % 100));
    }
    return b;
}

int main() {
    std::string text = generate(200000);
    std::unordered_map<std::string, double> total;
    std::unordered_map<std::string, long> names;
    for (const Row &r : parse(text)) {
        total[r.city + "/" + r.category] += r.amount;
        names[r.name] += 1;
    }
    std::vector<std::string> keys;
    for (auto &[k, v] : total) keys.push_back(k);
    std::sort(keys.begin(), keys.end());
    for (auto &k : keys) printf("%-24s %12.2f\n", k.c_str(), total[k]);
    printf("%zu\n", names.size());
}
