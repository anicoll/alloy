// DEFLATE compression at level 6 of 4 MB of text, by zlib.
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <zlib.h>

// Log-like text, the same in every language's version.
static unsigned char *text(size_t size) {
  static const char *words[32] = {"the", "request", "of", "served", "and", "a", "connection", "to", "in", "error", "user", "is", "value", "not", "file", "time", "with", "status", "for", "found", "cache", "on", "retry", "from", "server", "response", "bytes", "by", "path", "index", "new", "closed"};
  unsigned char *out = malloc(size + 64);
  uint32_t x = 1;
  for (size_t at = 0; at < size;) {
    x = x * 1103515245u + 12345u;
    unsigned a = (x >> 16) % 32, b = (x >> 8) % 32;
    for (const char *w = words[a * b / 32]; *w; w++) out[at++] = *w;
    if (x >> 27 < 6) {
      unsigned n = (x >> 5) % 100000;
      out[at++] = '=';
      for (; n > 0; n /= 10) out[at++] = '0' + n % 10;
    }
    out[at++] = x >> 28 == 15 ? '\n' : ' ';
  }
  return out;
}

int main(void) {
  size_t size = 1 << 22, room = size + size / 8 + 64, packed = 0;
  unsigned char *data = text(size), *small = malloc(room), *back = malloc(size);
  for (int i = 0; i < 20; i++) {
    z_stream z = {0};
    deflateInit2(&z, 6, Z_DEFLATED, -15, 8, Z_DEFAULT_STRATEGY);
    z.next_in = data, z.avail_in = size, z.next_out = small, z.avail_out = room;
    deflate(&z, Z_FINISH);
    packed = z.total_out;
    deflateEnd(&z);
  }
  z_stream z = {0};
  inflateInit2(&z, -15);
  z.next_in = small, z.avail_in = packed, z.next_out = back, z.avail_out = size;
  int ok = inflate(&z, Z_FINISH) == Z_STREAM_END && z.total_out == size && memcmp(data, back, size) == 0;
  inflateEnd(&z);
  printf("%zu %s %s\n", size, packed < size / 2 ? "true" : "false", ok ? "true" : "false");
  return 0;
}
