#include <cstdio>
#include <string>
#include <unordered_map>
#include <vector>

struct Slot { std::string key; long value; long prev, next; };

struct Cache {
    std::vector<Slot> slots;
    std::unordered_map<std::string, long> index;
    size_t room;
    long head = -1, tail = -1;

    void unlink(long i) {
        long p = slots[i].prev, n = slots[i].next;
        if (p >= 0) slots[p].next = n; else head = n;
        if (n >= 0) slots[n].prev = p; else tail = p;
    }
    void to_front(long i) {
        slots[i].prev = -1;
        slots[i].next = head;
        if (head >= 0) slots[head].prev = i; else tail = i;
        head = i;
    }
    bool get(const std::string &key, long &out) {
        auto it = index.find(key);
        if (it == index.end()) return false;
        long i = it->second;
        if (i != head) {
            unlink(i);
            to_front(i);
        }
        out = slots[i].value;
        return true;
    }
    void put(const std::string &key, long value) {
        auto it = index.find(key);
        if (it != index.end()) {
            slots[it->second].value = value;
            unlink(it->second);
            to_front(it->second);
            return;
        }
        long i = slots.size();
        if (slots.size() < room) slots.push_back({key, value, -1, -1});
        else {
            i = tail;
            unlink(i);
            index.erase(slots[i].key);
            slots[i].key = key;
            slots[i].value = value;
        }
        index[key] = i;
        to_front(i);
    }
};

int main() {
    Cache c;
    c.room = 10000;
    long hits = 0, sum = 0, x = 99;
    for (long i = 0; i < 3000000; i++) {
        x = (x * 1103515245 + 12345) % 2147483648;
        long r = x >> 9, k = r % 40000, v;
        if (r & 3) k = r % 5000;
        std::string key = "user:" + std::to_string(k);
        if (c.get(key, v)) {
            hits++;
            sum += v;
        } else c.put(key, i);
    }
    printf("%ld %ld\n", hits, sum);
}
