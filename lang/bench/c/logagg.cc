#include <algorithm>
#include <cstdio>
#include <string>
#include <string_view>
#include <unordered_map>
#include <vector>
#include <charconv>

struct Stat { std::string key; long count, bytes, slowest; };

static std::string make_log(int lines) {
    const char *methods[] = {"GET", "POST", "PUT", "DELETE"};
    const char *paths[] = {"/", "/users", "/users/profile", "/orders", "/orders/items", "/static/app.js", "/health", "/login"};
    std::string b;
    long x = 7;
    for (int i = 0; i < lines; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        b += "2024-05-01T10:00:";
        b += std::to_string(10 + i % 50);
        b += " ";
        b += methods[(x >> 10) % 4];
        b += " ";
        b += paths[(x >> 13) % 8];
        if ((x >> 20 & 3) == 0) {
            b += "/";
            b += std::to_string(x >> 9 & 127);
        }
        b += " 200 ";
        b += std::to_string(x >> 7 & 65535);
        b += " ";
        b += std::to_string(x >> 16 & 1023);
        b += "ms\n";
    }
    return b;
}

static bool number(std::string_view s, long &v) {
    auto r = std::from_chars(s.data(), s.data() + s.size(), v);
    return r.ec == std::errc() && r.ptr == s.data() + s.size();
}

static bool parse(std::string_view line, std::unordered_map<std::string, Stat> &stats) {
    std::vector<std::string_view> f;
    for (size_t i = 0; i < line.size();) {
        while (i < line.size() && line[i] == ' ') i++;
        size_t start = i;
        while (i < line.size() && line[i] != ' ') i++;
        if (i > start) f.push_back(line.substr(start, i - start));
    }
    if (f.size() != 6) return false;
    long size, ms;
    if (f[5].size() < 2 || !number(f[4], size) || !number(f[5].substr(0, f[5].size() - 2), ms)) return false;
    std::string key = std::string(f[1]) + " " + std::string(f[2]);
    Stat &s = stats[key];
    if (s.count == 0) s.key = key;
    s.count++;
    s.bytes += size;
    s.slowest = std::max(s.slowest, ms);
    return true;
}

int main() {
    std::string log = make_log(400000);
    std::unordered_map<std::string, Stat> stats;
    int bad = 0;
    std::vector<std::string_view> lines;
    std::string_view rest = log;
    for (size_t at; (at = rest.find('\n')) != rest.npos; rest.remove_prefix(at + 1)) lines.push_back(rest.substr(0, at));
    lines.push_back(rest);
    for (auto line : lines) bad += !parse(line, stats);
    std::vector<Stat> all;
    for (auto &[k, s] : stats) all.push_back(s);
    std::sort(all.begin(), all.end(), [](const Stat &a, const Stat &b) { return a.bytes != b.bytes ? a.bytes > b.bytes : a.key < b.key; });
    for (int i = 0; i < 10; i++) printf("%-24s %6ld %12ld %5ld\n", all[i].key.c_str(), all[i].count, all[i].bytes, all[i].slowest);
    printf("%zu %d\n", all.size(), bad);
}
