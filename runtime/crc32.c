// The CRC-32 of hash/crc32 (the IEEE polynomial, bits reflected) with the
// processor's help. ALLOY_CRC32=table in the environment turns it off, for the
// tests of the table code in the library.
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#include "alloy_rt.h"

#if defined(__x86_64__)
#include <immintrin.h>

static int have_instructions(void) {
#if defined(__PCLMUL__) && defined(__SSE4_1__)
  return 1;
#else
  __builtin_cpu_init();
  return __builtin_cpu_supports("pclmul") && __builtin_cpu_supports("sse4.1");
#endif
}

// Folding by carry-less multiplication, as in Intel's "Fast CRC Computation for
// Generic Polynomials Using PCLMULQDQ Instruction": four 128-bit values are
// carried 64 bytes on at a time, then folded into one, and that is reduced to
// 32 bits. The constants are powers of x modulo the polynomial.
__attribute__((target("pclmul,sse4.1"))) static inline __m128i fold(__m128i x, __m128i k, __m128i next) {
  return _mm_xor_si128(next, _mm_xor_si128(_mm_clmulepi64_si128(x, k, 0x00), _mm_clmulepi64_si128(x, k, 0x11)));
}

// n is at least 64 and a multiple of 16.
__attribute__((target("pclmul,sse4.1"))) static uint32_t crc32_bulk(uint32_t state, const uint8_t *p, int64_t n) {
  const __m128i by64 = _mm_set_epi64x(0x1c6e41596, 0x154442bd4);
  const __m128i by16 = _mm_set_epi64x(0x0ccaa009e, 0x1751997d0);
  const __m128i by8 = _mm_set_epi64x(0, 0x163cd6124);
  const __m128i poly = _mm_set_epi64x(0x1f7011641, 0x1db710641);
  const __m128i low = _mm_setr_epi32(~0, 0, ~0, 0);
  const __m128i *at = (const __m128i *)p;
  __m128i a = _mm_xor_si128(_mm_loadu_si128(at), _mm_cvtsi32_si128((int)state));
  __m128i b = _mm_loadu_si128(at + 1);
  __m128i c = _mm_loadu_si128(at + 2);
  __m128i d = _mm_loadu_si128(at + 3);
  at += 4;
  n -= 64;
  for (; n >= 64; n -= 64, at += 4) {
    a = fold(a, by64, _mm_loadu_si128(at));
    b = fold(b, by64, _mm_loadu_si128(at + 1));
    c = fold(c, by64, _mm_loadu_si128(at + 2));
    d = fold(d, by64, _mm_loadu_si128(at + 3));
  }
  a = fold(a, by16, b);
  a = fold(a, by16, c);
  a = fold(a, by16, d);
  for (; n >= 16; n -= 16, at++) a = fold(a, by16, _mm_loadu_si128(at));
  // 128 bits to 64, then Barrett reduction to 32.
  a = _mm_xor_si128(_mm_srli_si128(a, 8), _mm_clmulepi64_si128(a, by16, 0x10));
  b = _mm_srli_si128(a, 4);
  a = _mm_xor_si128(_mm_clmulepi64_si128(_mm_and_si128(a, low), by8, 0x00), b);
  b = _mm_clmulepi64_si128(_mm_and_si128(a, low), poly, 0x10);
  b = _mm_clmulepi64_si128(_mm_and_si128(b, low), poly, 0x00);
  return (uint32_t)_mm_extract_epi32(_mm_xor_si128(a, b), 1);
}

#elif defined(__aarch64__)
#if defined(__linux__)
#include <sys/auxv.h>
#elif defined(__APPLE__)
#include <sys/sysctl.h>
#endif

static int have_instructions(void) {
#if defined(__ARM_FEATURE_CRC32)
  return 1;
#elif defined(__linux__)
  return (getauxval(AT_HWCAP) & (1 << 7)) != 0;  // HWCAP_CRC32
#elif defined(__APPLE__)
  int has = 0;
  size_t size = sizeof has;
  return sysctlbyname("hw.optional.armv8_crc32", &has, &size, NULL, 0) == 0 && has;
#else
  return 0;
#endif
}

__attribute__((target("crc"))) static uint32_t crc32_bulk(uint32_t state, const uint8_t *p, int64_t n) {
  for (; n >= 16; n -= 16, p += 16) {
    uint64_t x, y;
    memcpy(&x, p, 8);
    memcpy(&y, p + 8, 8);
    state = __builtin_arm_crc32d(__builtin_arm_crc32d(state, x), y);
  }
  return state;
}

#else
static int have_instructions(void) { return 0; }
static uint32_t crc32_bulk(uint32_t state, const uint8_t *p, int64_t n) {
  (void)p, (void)n;
  return state;
}
#endif

int64_t rt_crc32(uint32_t state, const uint8_t *p, int64_t n) {
  static int use;  // 0 not looked yet, 1 yes, -1 no
  int u = __atomic_load_n(&use, __ATOMIC_RELAXED);
  if (u == 0) {
    const char *env = getenv("ALLOY_CRC32");
    u = (env == NULL || strcmp(env, "table") != 0) && have_instructions() ? 1 : -1;
    __atomic_store_n(&use, u, __ATOMIC_RELAXED);
  }
  return u > 0 ? (int64_t)crc32_bulk(state, p, n) : -1;
}
