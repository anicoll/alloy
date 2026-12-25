// What differs between operating systems, as small functions with one interface.
// Included by rt_internal.h. The poller's half is in netpoll_*.h.
#ifndef ALLOY_OS_H
#define ALLOY_OS_H
#if defined(__linux__)
#include "os_linux.h"
#elif defined(__APPLE__)
#include "os_darwin.h"
#else
#error "alloy runtime: unsupported operating system"
#endif
#endif
