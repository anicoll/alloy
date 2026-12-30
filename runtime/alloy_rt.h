// The interface between compiled Alloy code and the C runtime.
// Sizes are bytes, lengths int64_t. Compiled into every program with LTO, so
// small functions here get inlined into Alloy code.
#ifndef ALLOY_RT_H
#define ALLOY_RT_H
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

typedef void (*rt_drop_fn)(void *);              // NULL: nothing to drop
typedef void (*rt_entry_fn)(void *env, void *result);

// Environment: ALLOY_THREADS sets the worker count, ALLOY_MAX_STACKS caps task
// stacks, ALLOY_SCHED_SEED=n runs a repeatable schedule on one thread.

// The compiled program's entry point. The runtime's main() runs it as the root
// task, flushes stdout and exits with its return value.
int32_t alloy_main(void);

// ---- memory: 16-byte aligned; free and realloc are given the old size ----
void *rt_alloc(int64_t size);                    // never NULL; size 0 gives a dummy
void *rt_alloc_zeroed(int64_t size);
void rt_free(void *p, int64_t size);
void *rt_realloc(void *p, int64_t old_size, int64_t new_size);

// Allocation counting for test builds (RT_COUNT_ALLOC): codegen calls these
// instead of the plain ones, with the source site. See alloc_count.c.
void *rt_alloc_loc(int64_t size, const char *file, int64_t file_len, int32_t line, int32_t col);
void *rt_alloc_zeroed_loc(int64_t size, const char *file, int64_t file_len, int32_t line, int32_t col);
void *rt_realloc_loc(void *p, int64_t old_size, int64_t new_size, const char *file, int64_t file_len, int32_t line, int32_t col);
// Reset the counters and start counting (limit -1: no budget). on/off pause
// counting. get sums all threads (-1s when counting is compiled out). over
// copies the first site that went past the limit, zeros when there is none.
void rt_count_reset(int64_t limit);
void rt_count_zero(void);  // zeroes counts, leaves counting on or off as it is
void rt_count_on(void);
void rt_count_off(void);
void rt_count_get(int64_t *n, int64_t *bytes);
void rt_count_over(const char **file, int64_t *file_len, int64_t *line, int64_t *col);

// The busy word of an own func that changes its captures. enter panics if the
// func is already running, in this task or another.
void rt_closure_enter(void *busy);
void rt_closure_leave(void *busy);
bool rt_closure_idle(void *busy);                // false: a panic ended a call; don't drop it

// ---- panics: flush stdout, print, exit(2), or end the innermost rt_guard ----
_Noreturn void rt_panic(const char *msg, int64_t len, const char *file, int64_t file_len, int32_t line);
_Noreturn void rt_panic_index(int64_t idx, int64_t len, const char *file, int64_t file_len, int32_t line);
_Noreturn void rt_panic_slice(int64_t idx, int64_t len, const char *file, int64_t file_len, int32_t line);
_Noreturn void rt_panic_div(const char *file, int64_t file_len, int32_t line);
_Noreturn void rt_exit(int32_t code);            // flushes stdout

// ---- I/O. Results below 0 are -errno ----
void rt_out_write(const uint8_t *p, int64_t n);  // buffered stdout; one call is atomic between tasks
void rt_out_flush(void);
int64_t rt_write(int32_t fd, const uint8_t *p, int64_t n);  // unbuffered, retries short writes
int64_t rt_read(int32_t fd, uint8_t *p, int64_t n);
// flags: 0 read, 1 write+create+truncate, 2 append+create. path needn't end in NUL.
int32_t rt_open(const uint8_t *path, int64_t path_len, int32_t flags);
int32_t rt_close(int32_t fd);
int64_t rt_file_size(int32_t fd);                // -1 if not a regular file
int32_t rt_remove(const uint8_t *path, int64_t path_len);
int32_t rt_mkdir(const uint8_t *path, int64_t path_len);
int32_t rt_stat(const uint8_t *path, int64_t path_len, int64_t *size, int32_t *is_dir);
// Directory listing: names separated by NUL into *out (rt_alloc'ed, *cap bytes); returns bytes used.
// Each name has its kind in front (see entry_kind) and a NUL after it; sorted; "." and ".." left out. *out and *cap are set only on success.
int64_t rt_readdir(const uint8_t *path, int64_t path_len, uint8_t **out, int64_t *cap);
int32_t rt_isatty(int32_t fd);
int64_t rt_argc(void);
const uint8_t *rt_argv(int64_t i, int64_t *len);
const uint8_t *rt_getenv(const uint8_t *name, int64_t name_len, int64_t *len); // NULL if unset
int64_t rt_strerror(int32_t err, uint8_t *buf, int64_t cap);  // returns length

// hmac.Equal: the time depends on n only.
bool rt_ct_equal(const uint8_t *a, const uint8_t *b, int64_t n);
// The CRC-32 state after p[0:n], n at least 64 and a multiple of 16, or -1 if
// the processor has no instructions for it.
int64_t rt_crc32(uint32_t state, const uint8_t *p, int64_t n);

// ---- time ----
int64_t rt_now_ns(void);                         // wall clock
int64_t rt_mono_ns(void);
void rt_sleep_ns(int64_t ns);                    // parks the task, not the thread

// ---- numbers. Return the length written; buf has at least 400 bytes ----
int64_t rt_fmt_float(double v, uint8_t verb, int32_t prec, int32_t bits, uint8_t *buf); // verb 'g','f','e'; prec -1 = shortest that round-trips, Go's format; buf holds prec + 320 bytes, 512 if prec <= 100
bool rt_parse_float(const uint8_t *p, int64_t n, double *out);

// ---- tasks: stackful coroutines on a work-stealing pool ----
// A scope lives in the frame that opened it: 8 words, 16-byte aligned.
void rt_scope_init(void *scope);
void rt_scope_cancel(void *scope);
void rt_scope_join(void *scope);                 // waits for all tasks, releases them
// A task record holds the environment and the result. The scope owns one
// reference and the caller gets one.
void *rt_task_new(void *scope, rt_entry_fn entry, int64_t env_size, int64_t result_size, rt_drop_fn drop_result);
void *rt_task_env(void *task);                   // fill this in, then start
void rt_task_start(void *task);
void *rt_task_wait(void *task);                  // blocks; returns the result storage. Panics the second time.
void rt_task_release(void *task);                // the one handle goes; an untaken result is dropped
bool rt_cancelled(void);                         // is the current task's scope, or one around it, cancelled
void rt_yield(void);
int64_t rt_num_cpus(void);

// ---- coroutines: a stack of their own, resumed by the caller, not scheduled ----
typedef void (*rt_entry1_fn)(void *arg);
void *rt_coro_new(void *entry, void *arg);       // entry is an rt_entry1_fn; nothing runs yet
bool rt_coro_resume(void *co);                   // to the next yield (true) or the end (false)
void rt_coro_yield(void *co);                    // only from inside co
bool rt_coro_suspended(void *co);                // started and not finished
void rt_coro_free(void *co);                     // never started, or finished
// Calls fn(arg), an rt_entry1_fn, on another stack. False if it panicked: all it
// started has ended then, without drops and defers.
bool rt_guard(void *fn, void *arg);

// ---- channels: elements are moved in and out with memcpy ----
void *rt_chan_new(int64_t elem_size, int64_t cap, rt_drop_fn drop_elem);
// A receive-only channel that yields one {wall ns, monotonic ns} pair once ns
// have passed. It needs no task.
void *rt_chan_timer(int64_t ns);
void *rt_chan_alarm(int64_t ns);
void rt_chan_retain(void *ch);
void rt_chan_release(void *ch);                  // last one drops what is queued
bool rt_chan_send(void *ch, const void *elem);   // false if cancelled (elem not taken); panics if closed
bool rt_chan_recv(void *ch, void *out);          // false if closed and empty, or cancelled
void rt_chan_close(void *ch);                    // closing twice panics
int64_t rt_chan_len(void *ch);

typedef struct {
  void *ch;
  void *elem;                                    // send: source; receive: destination
  int32_t is_send;
  int32_t ok;                                    // out, receive: 1 got a value, 0 closed
} rt_select_case;                                // 24 bytes
// Index of the case that ran; -1 for default, or for cancellation when no case is ready.
int64_t rt_select(rt_select_case *cases, int64_t n, bool has_default);

// ---- locks: one word, zero is unlocked; blocks the task, not the thread ----
void rt_mutex_lock(void *m);
void rt_mutex_unlock(void *m);
void rt_rw_lock(void *m, bool write);         // 4 words, zero is unlocked
void rt_rw_unlock(void *m, bool write);
bool rt_rw_poisoned(void *m);
// Between lock and unlock: what a panic is to do with the lock. The node is 4
// words in the caller's frame. kind is a HELD_ constant of rt_internal.h.
void rt_held_enter(void *node, void *lock, int64_t kind);
void rt_held_leave(void *node);
#endif
