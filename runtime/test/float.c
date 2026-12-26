// Reads "bits32 hexbits verb prec" lines and prints what rt_fmt_float makes of
// them, then checks that rt_parse_float reads shortest forms back exactly.
// Lines starting with 'p' are parse requests: "p text". run.sh compares the
// output with Go's strconv.
#include "t.h"

int32_t alloy_main(void) {
  static char line[2048];
  while (fgets(line, sizeof line, stdin)) {
    if (line[0] == 'p') {
      double v = 0;
      size_t n = strlen(line);
      bool ok = rt_parse_float((const uint8_t *)line + 2, (int64_t)n - 3, &v);
      uint64_t u;
      memcpy(&u, &v, 8);
      printf("%d %016llx\n", ok, ok ? (unsigned long long)u : 0ull);
      continue;
    }
    int bits, prec;
    unsigned long long u;
    char verb;
    if (sscanf(line, "%d %llx %c %d", &bits, &u, &verb, &prec) != 4) return 1;
    double v;
    if (bits == 32) {
      uint32_t w = (uint32_t)u;
      float f;
      memcpy(&f, &w, 4);
      v = f;
    } else {
      memcpy(&v, &u, 8);
    }
    static uint8_t buf[8192];  // prec + 320 at most
    int64_t n = rt_fmt_float(v, (uint8_t)verb, prec, bits, buf);
    fwrite(buf, 1, (size_t)n, stdout);
    putchar('\n');
  }
  return 0;
}
