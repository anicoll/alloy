// The local time zone, from the C library: it reads TZ and /etc/localtime.
#include "rt_internal.h"
#include <pthread.h>
#include <time.h>

static pthread_once_t zone_once = PTHREAD_ONCE_INIT;

// rt_zone returns the offset of local time from UTC in seconds at a Unix time,
// and writes the zone's abbreviation (at most 16 bytes).
int64_t rt_zone(int64_t unix_sec, uint8_t *abbrev, int64_t *n) {
  pthread_once(&zone_once, tzset);
  time_t t = (time_t)unix_sec;
  struct tm tm;
  *n = 0;
  if (!localtime_r(&t, &tm)) return 0;
  if (tm.tm_zone) {
    int64_t len = (int64_t)strnlen(tm.tm_zone, 16);
    memcpy(abbrev, tm.tm_zone, (size_t)len);
    *n = len;
  }
  return tm.tm_gmtoff;
}

// The level of package log: there are no mutable package variables.
static _Atomic int64_t log_level;

int64_t rt_log_level(void) { return atomic_load_explicit(&log_level, memory_order_relaxed); }
void rt_log_set_level(int64_t l) { atomic_store_explicit(&log_level, l, memory_order_relaxed); }
