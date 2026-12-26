// Float formatting (identical to Go's strconv) and parsing.
// Shortest digits use Giulietti's Schubfach; fixed precision uses glibc, which
// is exact and rounds half to even like Go.
#include "rt_internal.h"
#include <locale.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include "pow10_table.h"

typedef unsigned __int128 u128;

static inline int64_t log2_pow10(int64_t e) { return (e * 1741647) >> 19; }

static inline uint64_t round_to_odd(const uint64_t *g, uint64_t cp) {
  u128 x = (u128)g[1] * cp;
  u128 y = (u128)g[0] * cp;
  u128 z = y + (uint64_t)(x >> 64);
  return (uint64_t)(z >> 64) | ((uint64_t)z > 1);
}

// The shortest d * 10^k that rounds to c * 2^q. closer: the gap below is half.
// This function, round_to_odd and log2_pow10 follow Alexander Bolz's C++
// version (https://github.com/abolz/Drachennest, src/schubfach_64.cc), changed:
//   Copyright 2020 Alexander Bolz
//   Distributed under the Boost Software License, Version 1.0.
//   (See LICENSE-BOOST.txt in this directory.)
static uint64_t shortest(uint64_t c, int q, bool closer, int *k_out) {
  bool odd = c & 1;
  uint64_t cbl = 4 * c - 2 + closer, cb = 4 * c, cbr = 4 * c + 2;
  int k = (int)((q * (int64_t)1262611 - (closer ? 524031 : 0)) >> 22);
  int h = q + (int)log2_pow10(-k) + 1;
  const uint64_t *g = rt_pow10[-k - RT_POW10_MIN];
  uint64_t vbl = round_to_odd(g, cbl << h);
  uint64_t vb = round_to_odd(g, cb << h);
  uint64_t vbr = round_to_odd(g, cbr << h);
  uint64_t lower = vbl + odd, upper = vbr - odd;
  uint64_t s = vb / 4;
  if (s >= 10) {
    uint64_t sp = s / 10;
    bool up = lower <= 40 * sp, wp = 40 * sp + 40 <= upper;
    if (up != wp) {
      *k_out = k + 1;
      return sp + wp;
    }
  }
  *k_out = k;
  bool u = lower <= 4 * s, w = 4 * s + 4 <= upper;
  if (u != w) return s + w;
  uint64_t mid = 4 * s + 2;
  return s + (vb > mid || (vb == mid && (s & 1)));
}

static const char pairs[] =
    "00010203040506070809101112131415161718192021222324"
    "25262728293031323334353637383940414243444546474849"
    "50515253545556575859606162636465666768697071727374"
    "75767778798081828384858687888990919293949596979899";

// Digits of v (> 0) without trailing zeros; sets the decimal point position for
// v * 10^k.
static int digits_of(uint64_t v, int k, char *d, int *dp) {
  while (v % 10 == 0) v /= 10, k++;
  char t[24];
  int i = sizeof t;
  while (v >= 100) {
    i -= 2;
    memcpy(t + i, pairs + 2 * (v % 100), 2);
    v /= 100;
  }
  if (v >= 10) {
    i -= 2;
    memcpy(t + i, pairs + 2 * v, 2);
  } else {
    t[--i] = (char)('0' + v);
  }
  int n = (int)sizeof t - i;
  memcpy(d, t + i, (size_t)n);
  *dp = n + k;
  return n;
}

// d.ddde±XX with exactly prec digits after the point (Go's %e).
static int64_t fmt_e(uint8_t *out, bool neg, const char *d, int nd, int dp, int prec) {
  uint8_t *o = out;
  if (neg) *o++ = '-';
  *o++ = nd ? (uint8_t)d[0] : '0';
  if (prec > 0) {
    *o++ = '.';
    for (int i = 1; i <= prec; i++) *o++ = i < nd ? (uint8_t)d[i] : '0';
  }
  *o++ = 'e';
  int e = nd ? dp - 1 : 0;
  *o++ = e < 0 ? '-' : '+';
  if (e < 0) e = -e;
  if (e >= 100) *o++ = (uint8_t)('0' + e / 100), e %= 100;
  memcpy(o, pairs + 2 * e, 2);
  return o + 2 - out;
}

static int64_t fmt_f(uint8_t *out, bool neg, const char *d, int nd, int dp, int prec) {
  uint8_t *o = out;
  if (neg) *o++ = '-';
  if (dp > 0) {
    int m = nd < dp ? nd : dp;
    memcpy(o, d, (size_t)m);
    o += m;
    for (; m < dp; m++) *o++ = '0';
  } else {
    *o++ = '0';
  }
  if (prec > 0) {
    *o++ = '.';
    for (int i = 0; i < prec; i++) {
      int j = dp + i;
      *o++ = j >= 0 && j < nd ? (uint8_t)d[j] : '0';
    }
  }
  return o - out;
}

// Fixed precision goes through printf for the digits. A double has at most 767
// significant digits and 1074 decimals; what is asked for past that is zeros.
#define BUF_MAX 824
#define SIG_MAX 800
#define DEC_MAX 1074

static int64_t fmt_special(uint8_t *buf, double v) {
  const char *s = isnan(v) ? "NaN" : v > 0 ? "+Inf" : "-Inf";
  size_t n = strlen(s);
  memcpy(buf, s, n);
  return (int64_t)n;
}

int64_t rt_fmt_float(double v, uint8_t verb, int32_t prec, int32_t bits, uint8_t *buf) {
  if (bits == 32) v = (double)(float)v;
  if (RT_UNLIKELY(!isfinite(v))) return fmt_special(buf, v);
  bool neg = signbit(v);
  char d[BUF_MAX];
  int nd = 0, dp = 0;

  if (prec < 0) {
    if (v != 0) {
      uint64_t c;
      int q;
      bool closer;
      if (bits == 32) {
        uint32_t u;
        float f = (float)v;
        memcpy(&u, &f, 4);
        uint32_t m = u & 0x7fffff;
        int ex = (u >> 23) & 0xff;
        c = ex ? m | 0x800000 : m;
        q = (ex ? ex : 1) - 150;
        closer = m == 0 && ex > 1;
      } else {
        uint64_t u;
        memcpy(&u, &v, 8);
        uint64_t m = u & 0xfffffffffffffull;
        int ex = (int)(u >> 52) & 0x7ff;
        c = ex ? m | (1ull << 52) : m;
        q = (ex ? ex : 1) - 1075;
        closer = m == 0 && ex > 1;
      }
      int k;
      if (q <= 0 && q > -64 && (c & ((1ull << -q) - 1)) == 0) {
        nd = digits_of(c >> -q, 0, d, &dp);  // exact integer
      } else {
        uint64_t s = shortest(c, q, closer, &k);
        nd = digits_of(s, k, d, &dp);
      }
    }
    if (verb == 'g') {
      int e = dp - 1;
      // As strconv: shortest 'g' (Go's %v) switches to 'e' from exponent 6 up.
      if (nd && (e < -4 || e >= 6)) return fmt_e(buf, neg, d, nd, dp, nd - 1);
      int p = nd - dp;
      return fmt_f(buf, neg, d, nd, dp, p > 0 ? p : 0);
    }
    if (verb == 'e') return fmt_e(buf, neg, d, nd, dp, nd > 0 ? nd - 1 : 0);
    int p = nd - dp;
    return fmt_f(buf, neg, d, nd, dp, p > 0 ? p : 0);
  }

  if (verb == 'f') {
    int p = prec < DEC_MAX ? prec : DEC_MAX;
    // At most a sign, 309 digits, the point and p decimals.
    int n = snprintf((char *)buf, (size_t)p + 320, "%.*f", p, v);
    memset(buf + n, '0', (size_t)(prec - p));
    return n + (prec - p);
  }
  if (verb == 'g' && prec == 0) prec = 1;
  int sig = verb == 'e' ? prec + 1 : prec;
  if (v != 0) {
    snprintf(d, sizeof d, "%.*e", (sig < SIG_MAX ? sig : SIG_MAX) - 1, fabs(v));
    char *p = d;
    for (; *p != 'e'; p++)
      if (*p != '.') d[nd++] = *p;  // nd never passes p
    dp = atoi(p + 1) + 1;
    while (nd > 0 && d[nd - 1] == '0') nd--;
  }
  if (verb == 'e') return fmt_e(buf, neg, d, nd, dp, prec);
  int eprec = prec;
  if (eprec > nd && nd >= dp) eprec = nd;
  int e = dp - 1;
  if (nd && (e < -4 || e >= eprec)) {
    int p = prec > nd ? nd : prec;
    return fmt_e(buf, neg, d, nd, dp, p - 1);
  }
  int p = prec > dp ? nd : prec;
  p -= dp;
  return fmt_f(buf, neg, d, nd, dp, p > 0 ? p : 0);
}

// ---- parsing ----

static const double exact_pow10[] = {1e0,  1e1,  1e2,  1e3,  1e4,  1e5,  1e6,  1e7,
                                     1e8,  1e9,  1e10, 1e11, 1e12, 1e13, 1e14, 1e15,
                                     1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22};

static inline bool digit(uint8_t c) { return (unsigned)(c - '0') < 10; }
static inline bool hexdigit(uint8_t c) { return digit(c) || (unsigned)((c | 32) - 'a') < 6; }

static bool word_is(const uint8_t *p, int64_t n, const char *w) {
  if ((int64_t)strlen(w) != n) return false;
  for (int64_t i = 0; i < n; i++)
    if ((p[i] | 32) != w[i]) return false;
  return true;
}

static RT_NOINLINE bool parse_slow(const uint8_t *p, int64_t n, double *out) {
  static _Atomic(locale_t) cloc;
  locale_t loc = atomic_load(&cloc);
  if (!loc) {
    locale_t fresh = newlocale(LC_ALL_MASK, "C", (locale_t)0), none = (locale_t)0;
    if (atomic_compare_exchange_strong(&cloc, &none, fresh)) loc = fresh;
    else freelocale(fresh), loc = none;
  }
  char buf[128];
  char *s = n < (int64_t)sizeof buf ? buf : malloc((size_t)n + 1);
  if (!s) rt_fatal("out of memory");
  memcpy(s, p, (size_t)n);
  s[n] = 0;
  char *end;
  double v = strtod_l(s, &end, loc);
  bool ok = end == s + n && isfinite(v);  // overflow is an error, as in Go
  if (s != buf) free(s);
  if (ok) *out = v;
  return ok;
}

bool rt_parse_float(const uint8_t *p, int64_t n, double *out) {
  if (n <= 0) return false;
  int64_t i = 0;
  bool neg = p[0] == '-';
  if (p[0] == '-' || p[0] == '+') i = 1;
  if (i == n) return false;
  if (!digit(p[i]) && p[i] != '.') {
    if (word_is(p + i, n - i, "inf") || word_is(p + i, n - i, "infinity")) {
      *out = neg ? -INFINITY : INFINITY;
      return true;
    }
    if (i == 0 && word_is(p, n, "nan")) {
      uint64_t qnan = 0x7ff8000000000001u;  // Go's math.NaN()
      memcpy(out, &qnan, 8);
      return true;
    }
    return false;
  }
  if (n - i > 2 && p[i] == '0' && (p[i + 1] | 32) == 'x') {  // hex needs a p exponent
    int64_t j = i + 2, nd = 0;
    while (j < n && hexdigit(p[j])) j++, nd++;
    if (j < n && p[j] == '.')
      for (j++; j < n && hexdigit(p[j]); j++) nd++;
    if (!nd || j >= n || (p[j] | 32) != 'p') return false;
    j++;
    if (j < n && (p[j] == '+' || p[j] == '-')) j++;
    if (j >= n) return false;
    while (j < n && digit(p[j])) j++;
    return j == n && parse_slow(p, n, out);
  }
  uint64_t m = 0;
  int64_t nd = 0, sig = 0, e = 0;
  for (; i < n && digit(p[i]); i++, nd++) {
    if (sig < 19) m = m * 10 + (p[i] - '0'), sig += m != 0;
    else sig++, e++;
  }
  if (i < n && p[i] == '.') {
    for (i++; i < n && digit(p[i]); i++, nd++) {
      if (sig < 19) m = m * 10 + (p[i] - '0'), sig += m != 0, e--;
      else sig++;
    }
  }
  if (!nd) return false;
  if (i < n && (p[i] | 32) == 'e') {
    i++;
    bool eneg = i < n && p[i] == '-';
    if (i < n && (p[i] == '-' || p[i] == '+')) i++;
    if (i >= n || !digit(p[i])) return false;
    int64_t x = 0;
    for (; i < n && digit(p[i]); i++)
      if (x < 100000) x = x * 10 + (p[i] - '0');
    e += eneg ? -x : x;
  }
  if (i != n) return false;
  if (sig <= 19 && m <= (1ull << 53) && e >= -22 && e <= 22) {
    double v = (double)m;
    v = e < 0 ? v / exact_pow10[-e] : v * exact_pow10[e];
    *out = neg ? -v : v;
    return true;
  }
  return parse_slow(p, n, out);
}
