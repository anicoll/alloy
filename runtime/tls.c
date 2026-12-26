// TLS for std crypto/tls, by the system's OpenSSL 3, which is loaded when a
// program first needs it.
//
// OpenSSL never sees the socket: it reads and writes two memory BIOs, and the
// code here moves bytes between them and the non-blocking descriptor. One lock
// per connection covers the SSL object, its BIOs and the socket calls that fill
// and empty them. Nothing waits while holding it: a task that would block notes
// the descriptor's sequence number under the lock, lets go and parks in the
// netpoller, so one task can read while another writes, and each can time out
// or be cancelled. Whoever makes progress another waiter may need wakes it.
//
// Between a call into OpenSSL and reading its error queue, which is the
// thread's, there must be no task switch.
#include "netpoll.h"
#include "tls_openssl.h"
#include <arpa/inet.h>
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <unistd.h>

// Results: 0 or more, -errno, or one of these. The text for TLS_FAILED is the
// connection's.
#define TLS_FAILED (-200000)
#define TLS_CUT (-200001)
enum { AGAIN_READ = -300000, AGAIN_WRITE, BUSY };

#define ERR_CAP 512
#define CHUNK_IN (32 * 1024)
#define CHUNK_OUT (64 * 1024)
#define RECORD 16384
#define MAX_PEM (16 << 20)
// Go's bound too: well below what AES-GCM allows for one key (2^24.5 records).
#ifndef TLS_REKEY_RECORDS
#define TLS_REKEY_RECORDS (1 << 23)
#endif

// ---- the library ----

static struct {
#define F(ret, name, args) ret(*name) args;
  OSSL_FUNCS(F)
#undef F
} o;
static pthread_mutex_t load_lock = PTHREAD_MUTEX_INITIALIZER;
static _Atomic bool loaded;
static X509_STORE *system_roots;  // under load_lock; kept for good

static void say(char *err, const char *text) { snprintf(err, ERR_CAP, "%s", text); }

static bool load_now(char *err) {
  static const char *const names[] = {
#if defined(__APPLE__)
      "/opt/homebrew/opt/openssl@3/lib/libssl.3.dylib",
      "/usr/local/opt/openssl@3/lib/libssl.3.dylib",
      "/opt/local/libexec/openssl3/lib/libssl.3.dylib",
      "/opt/local/lib/libssl.3.dylib",
      "/usr/local/lib/libssl.3.dylib",
#else
      "libssl.so.3",
#endif
  };
  void *lib = NULL;
  char why[256] = "";
  for (size_t i = 0; !lib && i < sizeof names / sizeof *names; i++) {
    lib = dlopen(names[i], RTLD_NOW | RTLD_LOCAL);
    const char *e = lib ? NULL : dlerror();
    if (e && !*why) snprintf(why, sizeof why, "%s", e);
  }
  if (!lib) {
#if defined(__APPLE__)
    snprintf(err, ERR_CAP, "OpenSSL 3 is needed and was not found (install it with: brew install openssl@3): %s", why);
#else
    snprintf(err, ERR_CAP, "OpenSSL 3 is needed and could not be loaded (install the package libssl3 or openssl-libs): %s", why);
#endif
    return false;
  }
#define F(ret, name, args)                                                              \
  if (!(*(void **)&o.name = dlsym(lib, #name))) {                                       \
    snprintf(err, ERR_CAP, "the OpenSSL library found has no %s: 3.0 or later is needed", #name); \
    dlclose(lib);                                                                       \
    return false;                                                                       \
  }
  OSSL_FUNCS(F)
#undef F
  // Without NO_ATEXIT it would free its tables in exit(), under the feet of
  // tasks on other threads.
  if (o.OpenSSL_version_num() < 0x30000000UL || !o.OPENSSL_init_ssl(OPENSSL_INIT_NO_ATEXIT, NULL)) {
    say(err, "the OpenSSL library found can't be used: 3.0 or later is needed");
    dlclose(lib);
    return false;
  }
  return true;
}

static RT_NOINLINE bool tls_load(char *err) {
  if (atomic_load_explicit(&loaded, memory_order_acquire)) return true;
  pthread_mutex_lock(&load_lock);
  bool ok = atomic_load(&loaded) || load_now(err);
  if (ok) atomic_store_explicit(&loaded, true, memory_order_release);
  pthread_mutex_unlock(&load_lock);
  return ok;
}

// Describes the oldest error of this thread's queue, the cause of the others,
// and empties it.
static void ossl_error(char *err, const char *fallback) {
  unsigned long e = o.ERR_get_error();
  o.ERR_clear_error();
  const char *s = e ? o.ERR_reason_error_string(e) : NULL;
  int reason = (int)(e & 0x7fffff);
  if (!s) s = fallback;
  if (reason == SSL_R_HTTP_REQUEST || reason == SSL_R_WRONG_VERSION_NUMBER || reason == SSL_R_PACKET_LENGTH_TOO_LONG)
    snprintf(err, ERR_CAP, "%s (is the other end speaking TLS?)", s);
  else if (reason >= SSL_AD_REASON_OFFSET && reason < SSL_AD_REASON_OFFSET + 256)
    snprintf(err, ERR_CAP, "the other end refused: %s", s);
  else say(err, s);
}

// ---- PEM ----

// Without this one OpenSSL asks at the terminal.
static int no_password(char *buf, int n, int rw, void *asked) {
  (void)buf, (void)n, (void)rw;
  *(bool *)asked = true;
  return -1;
}

static BIO *pem_open(const uint8_t *p, int64_t n, char *err) {
  if (n < 0 || n > MAX_PEM) {
    say(err, "the PEM data is too large");
    return NULL;
  }
  o.ERR_clear_error();
  BIO *b = o.BIO_new_mem_buf(n ? (const void *)p : "", (int)n);
  if (!b) ossl_error(err, "out of memory");
  return b;
}

// The next certificate; NULL at the end, and with *bad set for a broken one.
static X509 *pem_next(BIO *b, bool *bad) {
  bool asked = false;
  o.ERR_clear_error();
  X509 *x = o.PEM_read_bio_X509(b, NULL, no_password, &asked);
  if (!x) {
    unsigned long e = o.ERR_peek_last_error();
    *bad = !((e >> 23 & 0xff) == ERR_LIB_PEM && (e & 0x7fffff) == PEM_R_NO_START_LINE);
    if (!*bad) o.ERR_clear_error();
  }
  return x;
}

// Reads each certificate, into store if there is one. The number, or -1.
static int64_t pem_certs(X509_STORE *store, const uint8_t *p, int64_t n, char *err) {
  BIO *b = pem_open(p, n, err);
  if (!b) return -1;
  int64_t count = 0;
  bool bad = false;
  for (X509 *x; !bad && (x = pem_next(b, &bad)); o.X509_free(x)) {
    if (store && !o.X509_STORE_add_cert(store, x)) bad = true;
    count++;
  }
  if (bad) ossl_error(err, "bad certificate");
  else if (!count) say(err, "no certificate in the PEM data");
  o.BIO_free(b);
  return bad || !count ? -1 : count;
}

RT_NOINLINE int64_t rt_tls_pem_check(const uint8_t *p, int64_t n, char *err) {
  return tls_load(err) ? pem_certs(NULL, p, n, err) : -1;
}

// A certificate, those that lead from it to a root, and its key.
typedef struct {
  _Atomic int64_t refs;
  X509 *leaf;
  EVP_PKEY *key;
  OPENSSL_STACK *chain;
} tls_cert;

void rt_tls_cert_retain(void *p) { atomic_fetch_add_explicit(&((tls_cert *)p)->refs, 1, memory_order_relaxed); }

RT_NOINLINE void rt_tls_cert_release(void *p) {
  tls_cert *c = p;
  if (atomic_fetch_sub(&c->refs, 1) != 1) return;
  X509 *x;
  while (c->chain && (x = o.OPENSSL_sk_pop(c->chain))) o.X509_free(x);
  o.OPENSSL_sk_free(c->chain);
  o.X509_free(c->leaf);
  o.EVP_PKEY_free(c->key);  // clears it
  free(c);
}

RT_NOINLINE void *rt_tls_cert_parse(const uint8_t *cp, int64_t cn, const uint8_t *kp, int64_t kn, char *err) {
  if (!tls_load(err)) return NULL;
  tls_cert *c = calloc(1, sizeof *c);
  if (!c || !(c->chain = o.OPENSSL_sk_new_null())) rt_fatal("out of memory");
  atomic_store(&c->refs, 1);
  BIO *b = pem_open(cp, cn, err);
  if (!b) goto fail;
  bool bad = false;
  c->leaf = pem_next(b, &bad);
  for (X509 *x; c->leaf && !bad && (x = pem_next(b, &bad));)
    if (o.OPENSSL_sk_push(c->chain, x) <= 0) rt_fatal("out of memory");
  o.BIO_free(b);
  if (bad) {
    ossl_error(err, "bad certificate");
    goto fail;
  }
  if (!c->leaf) {
    say(err, "no certificate in the PEM data");
    goto fail;
  }
  if (!(b = pem_open(kp, kn, err))) goto fail;
  bool asked = false;
  c->key = o.PEM_read_bio_PrivateKey(b, NULL, no_password, &asked);
  o.BIO_free(b);
  if (!c->key) {
    if (asked) say(err, "the private key is encrypted, which isn't supported");
    else {
      char why[ERR_CAP];
      ossl_error(why, "nothing found");
      snprintf(err, ERR_CAP, "no usable private key in the PEM data (%.200s)", why);
    }
    goto fail;
  }
  if (!o.X509_check_private_key(c->leaf, c->key)) {
    say(err, "the private key does not belong to the certificate");
    goto fail;
  }
  o.ERR_clear_error();
  return c;
fail:
  o.ERR_clear_error();
  rt_tls_cert_release(c);
  return NULL;
}

// A whole file, to be freed after clearing. NULL with the reason in err.
static RT_NOINLINE uint8_t *slurp(const uint8_t *path, int64_t n, int64_t *len, char *err) {
  char name[4096];
  if (n <= 0 || n >= (int64_t)sizeof name || memchr(path, 0, (size_t)n)) {
    say(err, "bad file name");
    return NULL;
  }
  memcpy(name, path, (size_t)n);
  name[n] = 0;
  struct stat st;
  uint8_t *p = NULL;
  int fd = open(name, O_RDONLY | O_CLOEXEC | O_NONBLOCK), e = 0;
  if (fd < 0 || fstat(fd, &st) < 0) e = errno;
  else if (!S_ISREG(st.st_mode)) e = EINVAL;
  else if (st.st_size > MAX_PEM) e = EFBIG;
  if (!e) {
    size_t at = 0, size = (size_t)st.st_size;
    if (!(p = malloc(size + 1))) rt_fatal("out of memory");
    while (at < size) {
      ssize_t r = read(fd, p + at, size - at);
      if (r < 0 && errno == EINTR) continue;
      if (r < 0) e = errno;
      if (r <= 0) break;
      at += (size_t)r;
    }
    *len = (int64_t)at;
    if (e) {
      o.OPENSSL_cleanse(p, size);
      free(p);
      p = NULL;
    }
  }
  if (fd >= 0) close(fd);
  if (e) {
    char text[128];
    int64_t tn = rt_strerror(-e, (uint8_t *)text, sizeof text);
    snprintf(err, ERR_CAP, "%.300s: %.*s", name, (int)tn, text);
  }
  return p;
}

RT_NOINLINE void *rt_tls_cert_load(const uint8_t *cp, int64_t cn, const uint8_t *kp, int64_t kn, char *err) {
  if (!tls_load(err)) return NULL;
  int64_t certs = 0, keys = 0;
  uint8_t *key = NULL, *cert = slurp(cp, cn, &certs, err);
  void *out = NULL;
  if (cert && (key = slurp(kp, kn, &keys, err))) {
    out = rt_tls_cert_parse(cert, certs, key, keys, err);
    o.OPENSSL_cleanse(key, (size_t)keys);
  }
  free(key);
  free(cert);
  return out;
}

// ---- configurations ----

enum { CTX_SERVER = 1, CTX_NO_VERIFY = 2, CTX_ROOTS = 4, CTX_SYSTEM = 8 };

typedef struct {
  _Atomic int64_t refs;
  SSL_CTX *ssl;
  int flags;
  uint32_t alpn_len;
  int64_t ncerts;
  tls_cert **certs;
  uint8_t alpn[];
} tls_ctx;

void rt_tls_ctx_retain(void *p) { atomic_fetch_add_explicit(&((tls_ctx *)p)->refs, 1, memory_order_relaxed); }

RT_NOINLINE void rt_tls_ctx_release(void *p) {
  tls_ctx *c = p;
  if (atomic_fetch_sub(&c->refs, 1) != 1) return;
  o.SSL_CTX_free(c->ssl);
  for (int64_t i = 0; i < c->ncerts; i++) rt_tls_cert_release(c->certs[i]);
  free(c->certs);
  free(c);
}

static void add_system_roots(X509_STORE *s) {
  // The library's own places, or what SSL_CERT_FILE and SSL_CERT_DIR name.
  o.X509_STORE_set_default_paths(s);
  if (getenv(o.X509_get_default_cert_file_env()) || getenv("SSL_CERT_DIR") || access(o.X509_get_default_cert_file(), R_OK) == 0) return;
  // An OpenSSL built elsewhere looks where nothing is.
  static const char *const files[] = {
      "/etc/ssl/certs/ca-certificates.crt",                 // Debian, Arch, Alpine
      "/etc/pki/ca-trust/extracted/pem/tls-ca-bundle.pem",  // Fedora, RHEL
      "/etc/pki/tls/certs/ca-bundle.crt",
      "/etc/ssl/ca-bundle.pem",  // openSUSE
      "/etc/ssl/cert.pem",       // macOS, Alpine
  };
  for (size_t i = 0; i < sizeof files / sizeof *files; i++)
    if (access(files[i], R_OK) == 0 && o.X509_STORE_load_file(s, files[i])) return;
}

static bool set_roots(tls_ctx *c, const uint8_t *pem, int64_t n, char *err) {
  if (!(c->flags & CTX_ROOTS)) {
    pthread_mutex_lock(&load_lock);
    if (!system_roots && (system_roots = o.X509_STORE_new())) add_system_roots(system_roots);
    bool ok = system_roots != NULL;
    pthread_mutex_unlock(&load_lock);
    if (!ok) {
      say(err, "out of memory");
      return false;
    }
    o.SSL_CTX_set1_cert_store(c->ssl, system_roots);
    return true;
  }
  X509_STORE *s = o.X509_STORE_new();
  if (!s) {
    say(err, "out of memory");
    return false;
  }
  if (c->flags & CTX_SYSTEM) add_system_roots(s);
  // What is in a pool is trusted, whether or not it signed itself. An empty
  // pool trusts nothing.
  o.X509_STORE_set_flags(s, X509_V_FLAG_PARTIAL_CHAIN);
  bool ok = n == 0 || pem_certs(s, pem, n, err) > 0;
  if (ok) o.SSL_CTX_set1_cert_store(c->ssl, s);
  o.X509_STORE_free(s);
  return ok;
}

static int choose_alpn(SSL *s, const unsigned char **out, unsigned char *out_len, const unsigned char *in,
                       unsigned int in_len, void *arg) {
  (void)s;
  tls_ctx *c = arg;
  unsigned char *pick;
  if (o.SSL_select_next_proto(&pick, out_len, c->alpn, c->alpn_len, in, in_len) != OPENSSL_NPN_NEGOTIATED)
    return SSL_TLSEXT_ERR_ALERT_FATAL;
  *out = pick;
  return SSL_TLSEXT_ERR_OK;
}

// With several certificates: those for the name the client asks for, one of
// each kind of key, or else the first.
static int choose_cert(SSL *s, void *arg) {
  // Asked again when the client had to send another key share: it has chosen.
  if (o.SSL_get_certificate(s)) return 1;
  tls_ctx *c = arg;
  const char *name = o.SSL_get_servername(s, TLSEXT_NAMETYPE_host_name);
  bool any = false;
  for (int64_t i = 0; name && i < c->ncerts; i++) {
    tls_cert *t = c->certs[i];
    if (o.X509_check_host(t->leaf, name, strlen(name),
                          X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS | X509_CHECK_FLAG_NEVER_CHECK_SUBJECT, NULL) == 1 &&
        o.SSL_use_cert_and_key(s, t->leaf, t->key, (struct stack_st_X509 *)t->chain, 0) == 1)
      any = true;
  }
  o.ERR_clear_error();
  if (any) return 1;
  tls_cert *t = c->certs[0];
  return o.SSL_use_cert_and_key(s, t->leaf, t->key, (struct stack_st_X509 *)t->chain, 1) == 1;
}

// alpn is in the wire format. Keeps its own references to the certificates.
RT_NOINLINE void *rt_tls_ctx_new(int64_t flags, int64_t min_version, const uint8_t *alpn, int64_t alpn_len,
                                 const uint8_t *roots, int64_t roots_len, void *const *certs, int64_t ncerts,
                                 char *err) {
  if (!tls_load(err)) return NULL;
  tls_ctx *c = calloc(1, sizeof *c + (size_t)alpn_len);
  if (!c) rt_fatal("out of memory");
  atomic_store(&c->refs, 1);
  c->flags = (int)flags;
  c->alpn_len = (uint32_t)alpn_len;
  if (alpn_len) memcpy(c->alpn, alpn, (size_t)alpn_len);
  if (ncerts) {
    if (!(c->certs = malloc((size_t)ncerts * sizeof *c->certs))) rt_fatal("out of memory");
    for (; c->ncerts < ncerts; c->ncerts++) rt_tls_cert_retain(c->certs[c->ncerts] = certs[c->ncerts]);
  }
  o.ERR_clear_error();
  SSL_CTX *s = c->ssl = o.SSL_CTX_new(o.TLS_method());
  if (!s) goto fail;
  // The system's policy may ask for more than we do, not for less.
  if (o.SSL_CTX_ctrl(s, SSL_CTRL_GET_MIN_PROTO_VERSION, 0, NULL) < min_version &&
      !o.SSL_CTX_ctrl(s, SSL_CTRL_SET_MIN_PROTO_VERSION, min_version, NULL))
    goto fail;
  // For TLS 1.2; those of 1.3 are all like this: a fresh key for each
  // connection, authenticated encryption.
  if (!o.SSL_CTX_set_cipher_list(s, "ECDHE+AESGCM:ECDHE+CHACHA20")) goto fail;
  // No resumption: a ticket's key would outlive the connections it opens.
  o.SSL_CTX_set_options(s, SSL_OP_NO_RENEGOTIATION | SSL_OP_NO_COMPRESSION | SSL_OP_NO_TICKET);
  o.SSL_CTX_set_num_tickets(s, 0);
  o.SSL_CTX_ctrl(s, SSL_CTRL_SET_SESS_CACHE_MODE, SSL_SESS_CACHE_OFF, NULL);
  o.SSL_CTX_ctrl(s, SSL_CTRL_MODE, SSL_MODE_RELEASE_BUFFERS, NULL);
  bool server = flags & CTX_SERVER;
  if (server || flags & CTX_NO_VERIFY) {
    o.SSL_CTX_set_verify(s, SSL_VERIFY_NONE, NULL);
  } else {
    o.SSL_CTX_set_verify(s, SSL_VERIFY_PEER, NULL);
    if (!set_roots(c, roots, roots_len, err)) goto failed;
  }
  if (alpn_len && server) o.SSL_CTX_set_alpn_select_cb(s, choose_alpn, c);
  if (alpn_len && !server && o.SSL_CTX_set_alpn_protos(s, c->alpn, c->alpn_len) != 0) goto fail;
  if (server && c->ncerts > 1) {
    o.SSL_CTX_set_cert_cb(s, choose_cert, c);
  } else if (c->ncerts) {
    tls_cert *t = c->certs[0];
    if (o.SSL_CTX_use_cert_and_key(s, t->leaf, t->key, (struct stack_st_X509 *)t->chain, 1) != 1) goto fail;
  }
  o.ERR_clear_error();
  return c;
fail:
  ossl_error(err, "OpenSSL refused the configuration");
failed:
  rt_tls_ctx_release(c);
  return NULL;
}

// ---- connections ----

typedef struct {
  uint64_t lock;        // an rt_mutex word, for all that follows
  _Atomic bool ready;   // the handshake is done and sent
  bool done;            // done, perhaps with bytes still to send
  bool cut;             // a write failed: don't claim an orderly end
  bool closed;          // close_notify is made
  int fd, rwait, wwait; // tasks parked for each direction
  SSL *ssl;
  BIO *in, *out;        // the SSL object's: from the socket, for the socket
  tls_ctx *ctx;
  uint8_t *unsent;      // what the socket didn't take, before the rest of out
  int unsent_len, unsent_at;
  int64_t broken;       // TLS_FAILED once the SSL object can't be used
  int64_t rend, wend;   // the lasting result of reading and of writing
  int64_t records;      // since the last key change
  int64_t moved;        // bytes through the BIOs since they were made
  char host[256], err[ERR_CAP];
} rt_tls;

static bool good_host(const char *s) {
  if (!*s || *s == '.') return false;  // OpenSSL takes .x.y as any name below x.y
  for (; *s; s++)
    if (!((*s >= 'a' && *s <= 'z') || (*s >= 'A' && *s <= 'Z') || (*s >= '0' && *s <= '9') || *s == '-' ||
          *s == '.' || *s == '_'))
      return false;
  return true;
}

static bool set_name(rt_tls *t, const uint8_t *name, int64_t n, char *err) {
  bool verify = !(t->ctx->flags & CTX_NO_VERIFY);
  if (n > 0 && name[n - 1] == '.') n--;
  if (n == 0 && !verify) return true;
  // An empty name would switch the check off.
  if (n <= 0 || n >= (int64_t)sizeof t->host || memchr(name, 0, (size_t)n)) {
    say(err, "a client needs Config.ServerName or InsecureSkipVerify");
    return false;
  }
  memcpy(t->host, name, (size_t)n);
  t->host[n] = 0;
  unsigned char ip[16];
  int ip_len = inet_pton(AF_INET, t->host, ip) == 1 ? 4 : inet_pton(AF_INET6, t->host, ip) == 1 ? 16 : 0;
  if (!ip_len && !good_host(t->host)) {
    snprintf(err, ERR_CAP, "bad server name \"%s\"", t->host);
    return false;
  }
  X509_VERIFY_PARAM *p = o.SSL_get0_param(t->ssl);
  o.X509_VERIFY_PARAM_set_hostflags(p, X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS | X509_CHECK_FLAG_NEVER_CHECK_SUBJECT);
  bool ok = !verify || (ip_len ? o.X509_VERIFY_PARAM_set1_ip(p, ip, (size_t)ip_len)
                               : o.X509_VERIFY_PARAM_set1_host(p, t->host, (size_t)n)) == 1;
  // The name goes out in the clear; an address must not.
  if (ok && !ip_len) ok = o.SSL_ctrl(t->ssl, SSL_CTRL_SET_TLSEXT_HOSTNAME, TLSEXT_NAMETYPE_host_name, t->host) == 1;
  if (!ok) ossl_error(err, "bad server name");
  return ok;
}

// For a connected descriptor, which stays the caller's. name is the server's,
// for clients.
RT_NOINLINE void *rt_tls_new(void *ctx, int32_t fd, const uint8_t *name, int64_t n, char *err) {
  rt_tls *t = calloc(1, sizeof *t);
  if (!t) rt_fatal("out of memory");
  t->fd = fd;
  t->ctx = ctx;
  rt_tls_ctx_retain(ctx);
  o.ERR_clear_error();
  t->ssl = o.SSL_new(t->ctx->ssl);
  t->in = o.BIO_new(o.BIO_s_mem());
  t->out = o.BIO_new(o.BIO_s_mem());
  if (!t->ssl || !t->in || !t->out) rt_fatal("out of memory");
  o.SSL_set_bio(t->ssl, t->in, t->out);
  bool ok = true;
  if (t->ctx->flags & CTX_SERVER) {
    o.SSL_set_accept_state(t->ssl);
  } else {
    o.SSL_set_connect_state(t->ssl);
    ok = set_name(t, name, n, err);
  }
  if (ok) return t;
  o.SSL_free(t->ssl);
  rt_tls_ctx_release(t->ctx);
  free(t);
  return NULL;
}

// Everything below, up to the exported functions, is called with the lock held.

static int64_t broke(rt_tls *t) {
  t->broken = t->rend = t->wend = TLS_FAILED;
  t->cut = true;
  return TLS_FAILED;
}

// The SSL object has failed: say why, once and for all.
static int64_t fail(rt_tls *t) {
  long v = t->done || t->ctx->flags & (CTX_SERVER | CTX_NO_VERIFY) ? X509_V_OK : o.SSL_get_verify_result(t->ssl);
  const char *s = v == X509_V_OK ? NULL : o.X509_verify_cert_error_string(v);
  switch (v) {
    case X509_V_OK:
      ossl_error(t->err, "protocol error");
      return broke(t);
    case X509_V_ERR_HOSTNAME_MISMATCH:
    case X509_V_ERR_IP_ADDRESS_MISMATCH:
      snprintf(t->err, ERR_CAP, "the certificate is not valid for %s", t->host);
      break;
    case X509_V_ERR_CERT_HAS_EXPIRED: say(t->err, "the certificate has expired, or one it depends on"); break;
    case X509_V_ERR_CERT_NOT_YET_VALID: say(t->err, "the certificate is not valid yet, or one it depends on"); break;
    case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT:
    case X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY:
    case X509_V_ERR_UNABLE_TO_VERIFY_LEAF_SIGNATURE:
    case X509_V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT:
    case X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN:
      snprintf(t->err, ERR_CAP, "the certificate is signed by an unknown authority (%s)", s);
      break;
    default: snprintf(t->err, ERR_CAP, "the certificate was refused: %s", s);
  }
  o.ERR_clear_error();
  return broke(t);
}

// Hands the socket what OpenSSL has written. 0 when all of it is gone.
static RT_NOINLINE int64_t flush_out(rt_tls *t) {
  if (t->wend < 0 && t->wend != TLS_FAILED) return t->wend;
  for (;;) {
    while (t->unsent_at < t->unsent_len) {
      ssize_t r = send(t->fd, t->unsent + t->unsent_at, (size_t)(t->unsent_len - t->unsent_at), OS_NOSIGNAL);
      if (r >= 0) {
        t->unsent_at += (int)r;
        continue;
      }
      if (errno == EINTR) continue;
      if (errno == EAGAIN) return AGAIN_WRITE;
      int e = errno;
      t->cut = true;
      if (!t->wend) t->wend = -e;
      return -e;
    }
    t->unsent_at = t->unsent_len = 0;
    long n = o.BIO_ctrl(t->out, BIO_CTRL_PENDING, 0, NULL);
    if (n <= 0) {
      free(t->unsent);
      t->unsent = NULL;
      return 0;
    }
    if (!t->unsent && !(t->unsent = malloc(CHUNK_OUT + 4096))) rt_fatal("out of memory");
    t->unsent_len = o.BIO_read(t->out, t->unsent, CHUNK_OUT + 4096);
    if (t->unsent_len < 0) t->unsent_len = 0;
    t->moved += t->unsent_len;
  }
}

// Gives OpenSSL what has arrived. More than 0, 0 at the end, AGAIN_READ.
static RT_NOINLINE int64_t pull(rt_tls *t) {
  uint8_t *b = malloc(CHUNK_IN);
  if (!b) rt_fatal("out of memory");
  int64_t out;
  for (;;) {
    ssize_t r = recv(t->fd, b, CHUNK_IN, 0);
    if (r < 0 && errno == EINTR) continue;
    out = r >= 0 ? r : errno == EAGAIN ? AGAIN_READ : -errno;
    break;
  }
  if (out > 0) t->moved += out;
  if (out > 0 && o.BIO_write(t->in, b, (int)out) != (int)out) rt_fatal("out of memory");
  free(b);
  return out;
}

static int64_t shake(rt_tls *t) {
  if (t->broken) return t->broken;
  for (;;) {
    int e = 0;
    if (!t->done) {
      o.ERR_clear_error();
      int r = o.SSL_do_handshake(t->ssl);
      if (r != 1 && (e = o.SSL_get_error(t->ssl, r)) != SSL_ERROR_WANT_READ) {
        fail(t);
        flush_out(t);  // the alert
        return TLS_FAILED;
      }
      if (r == 1) {
        if (!(t->ctx->flags & (CTX_SERVER | CTX_NO_VERIFY))) {  // OpenSSL has seen to it
          X509 *peer = o.SSL_get1_peer_certificate(t->ssl);
          bool ok = peer && o.SSL_get_verify_result(t->ssl) == X509_V_OK;
          o.X509_free(peer);
          if (!ok) {
            say(t->err, "the server has not proved who it is");
            return broke(t);
          }
        }
        t->done = true;
      }
    }
    // When the socket fails, the other end may have said why before.
    int64_t f = flush_out(t);
    if (f == AGAIN_WRITE) return f;
    if (t->done) {
      if (f == 0) atomic_store_explicit(&t->ready, true, memory_order_release);
      return f;
    }
    int64_t p = pull(t);
    if (p == 0) {
      say(t->err, "the connection was closed during the handshake");
      return broke(t);
    }
    if (p < 0) return p == AGAIN_READ ? p : f < 0 ? f : p;
  }
}

static bool has_input(rt_tls *t) {
  return o.SSL_has_pending(t->ssl) || o.BIO_ctrl(t->in, BIO_CTRL_PENDING, 0, NULL) > 0;
}

// Up to n bytes, or with peek whether there are any. 0 is an orderly end.
static int64_t take(rt_tls *t, uint8_t *p, int64_t n, bool peek) {
  if (t->broken) return t->broken;
  int64_t got = 0;
  for (int pulls = 0;;) {
    if (t->rend < 0) return got ? got : t->rend;
    size_t k = 0;
    o.ERR_clear_error();
    int r = peek ? o.SSL_peek_ex(t->ssl, p, 1, &k) : o.SSL_read_ex(t->ssl, p + got, (size_t)(n - got), &k);
    int e = r == 1 ? 0 : o.SSL_get_error(t->ssl, r);
    if (r != 1 && e != SSL_ERROR_WANT_READ && e != SSL_ERROR_ZERO_RETURN) fail(t);
    // An alert, or the answer to a key update. If the socket is full it goes
    // out before the next write: a reader never waits for the other direction.
    if (o.BIO_ctrl(t->out, BIO_CTRL_PENDING, 0, NULL) > 0) flush_out(t);
    if (r == 1) {
      got += (int64_t)k;
      if (peek || got == n || !has_input(t)) return got;
      continue;
    }
    if (got || e == SSL_ERROR_ZERO_RETURN) return got;
    if (e != SSL_ERROR_WANT_READ) return t->rend;
    if (o.BIO_ctrl(t->out, BIO_CTRL_PENDING, 0, NULL) > 1 << 20) {
      say(t->err, "the other end asks for new keys and doesn't read them");
      return broke(t);
    }
    // Records without data can come for ever: let others run.
    if (++pulls > 32) return BUSY;
    int64_t in = pull(t);
    if (in == AGAIN_READ) return in;
    if (in <= 0) return t->rend = in < 0 ? in : TLS_CUT;
  }
}

// Encrypts up to CHUNK_OUT bytes and returns how many, or TLS_FAILED. AGAIN_READ
// if a reader has taken in part of a message such as a new ticket: OpenSSL wants
// the rest of it first.
static int64_t seal(rt_tls *t, const uint8_t *p, int64_t n) {
  if (n > CHUNK_OUT) n = CHUNK_OUT;
  o.ERR_clear_error();
  t->records += (n + RECORD - 1) / RECORD;
  // The key change goes out with the write after it. Not while a message is
  // half read, which refuses it: a later write sees to it.
  if (t->records >= TLS_REKEY_RECORDS && o.SSL_is_init_finished(t->ssl) && o.SSL_version(t->ssl) == TLS1_3_VERSION) {
    t->records = 0;
    if (o.SSL_key_update(t->ssl, SSL_KEY_UPDATE_NOT_REQUESTED) != 1) return fail(t);
  }
  size_t k = 0;
  int r = o.SSL_write_ex(t->ssl, p, (size_t)n, &k);
  if (r != 1) return o.SSL_get_error(t->ssl, r) == SSL_ERROR_WANT_READ ? AGAIN_READ : fail(t);
  return (int64_t)k;
}

// A memory BIO keeps the room of the most it has ever held. A connection that
// goes idle starts again with empty ones.
static void slim(rt_tls *t) {
  if (t->moved < CHUNK_OUT || t->unsent || o.BIO_ctrl(t->in, BIO_CTRL_PENDING, 0, NULL) > 0 ||
      o.BIO_ctrl(t->out, BIO_CTRL_PENDING, 0, NULL) > 0)
    return;
  BIO *in = o.BIO_new(o.BIO_s_mem()), *out = o.BIO_new(o.BIO_s_mem());
  if (!in || !out) rt_fatal("out of memory");
  o.SSL_set_bio(t->ssl, t->in = in, t->out = out);  // frees the old ones
  t->moved = 0;
}

// Releases the lock and parks until the descriptor is ready. seq must have been
// read under the lock, before what would have blocked was tried.
static int64_t wait_for(rt_tls *t, int dir, uint32_t seq, int64_t deadline) {
  int *waiting = dir ? &t->wwait : &t->rwait;
  ++*waiting;
  if (!dir && t->done) slim(t);
  rt_mutex_unlock(&t->lock);
  rt_out_flush_waiting();
  int w = rt_io_wait(t->fd, dir, seq, deadline);
  rt_mutex_lock(&t->lock);
  --*waiting;
  if (w < 0 && dir) t->cut = true;
  rt_mutex_unlock(&t->lock);
  return w;
}

static void unlock_and_wake(rt_tls *t, bool readers, bool writers) {
  readers &= t->rwait > 0;
  writers &= t->wwait > 0;
  int fd = t->fd;
  rt_mutex_unlock(&t->lock);
  if (readers) rt_io_wake(fd, 0);
  if (writers) rt_io_wake(fd, 1);
}

// The other end is not to take what it got for all there is.
void rt_tls_spoil(void *conn) {
  rt_tls *t = conn;
  rt_mutex_lock(&t->lock);
  t->cut = true;
  rt_mutex_unlock(&t->lock);
}

// OpenSSL has only part of a message: takes in more, and parks if there is none.
// rseq must have been read under the lock, which this releases. 0 to try again.
static int64_t rest(rt_tls *t, uint32_t rseq, int64_t deadline) {
  flush_out(t);
  int64_t in = t->rend < 0 ? t->rend : pull(t);
  if (in == AGAIN_READ) {
    int64_t r = wait_for(t, 0, rseq, deadline);
    if (r < 0) rt_tls_spoil(t);
    return r < 0 ? r : 0;
  }
  if (in == 0) in = TLS_CUT;
  if (in < 0) {
    t->rend = in;
    t->cut = true;
  }
  // A reader may be parked for what has just been taken off the socket.
  unlock_and_wake(t, true, in < 0);
  return in > 0 ? 0 : in;
}

// ---- called from std ----

RT_NOINLINE int64_t rt_tls_handshake(void *conn, int64_t deadline) {
  rt_tls *t = conn;
  while (!atomic_load_explicit(&t->ready, memory_order_acquire)) {
    rt_mutex_lock(&t->lock);
    uint32_t rseq = rt_io_seq(t->fd, 0), wseq = rt_io_seq(t->fd, 1);
    int64_t r = shake(t);
    if (r != AGAIN_READ && r != AGAIN_WRITE) {
      unlock_and_wake(t, true, true);
      return r;
    }
    int dir = r == AGAIN_WRITE;
    r = wait_for(t, dir, dir ? wseq : rseq, deadline);
    if (r < 0) return r;
  }
  return 0;
}

RT_NOINLINE int64_t rt_tls_read(void *conn, uint8_t *p, int64_t n, int64_t deadline) {
  rt_tls *t = conn;
  int64_t r = rt_tls_handshake(t, deadline);
  if (r < 0) return r;
  for (;;) {
    rt_mutex_lock(&t->lock);
    uint32_t seq = rt_io_seq(t->fd, 0);
    r = take(t, p, n, false);
    if (r == AGAIN_READ) {
      if ((r = wait_for(t, 0, seq, deadline)) < 0) return r;
      continue;
    }
    // Another reader may be parked for what has been taken off the socket.
    unlock_and_wake(t, r <= 0 || has_input(t), t->broken < 0);
    if (r != BUSY) return r;
    if (rt_cancelled()) return -ECANCELED;
    rt_yield();
  }
}

// All of a, then all of b.
RT_NOINLINE int64_t rt_tls_write(void *conn, const uint8_t *a, int64_t an, const uint8_t *b, int64_t bn,
                                 int64_t deadline) {
  rt_tls *t = conn;
  int64_t r = rt_tls_handshake(t, deadline), total = an + bn, done = 0;
  if (r < 0) return r;
  for (;;) {
    rt_mutex_lock(&t->lock);
    uint32_t seq = rt_io_seq(t->fd, 1), rseq = rt_io_seq(t->fd, 0);
    r = t->broken ? t->broken : t->closed ? -EPIPE : flush_out(t);
    for (int64_t room = CHUNK_OUT; r == 0 && done < total && room > 0;) {
      bool first = done < an;
      int64_t left = first ? an - done : total - done;
      int64_t k = seal(t, first ? a + done : b + (done - an), left < room ? left : room);
      if (k < 0) r = k;
      else done += k, room -= k;
    }
    if (r == AGAIN_READ) {
      if ((r = rest(t, rseq, deadline)) < 0) return r;
      continue;
    }
    if (r == 0) r = flush_out(t);
    if (r == AGAIN_WRITE) {
      if ((r = wait_for(t, 1, seq, deadline)) < 0) return r;
      continue;
    }
    if (r < 0) t->cut = true;
    unlock_and_wake(t, r < 0, true);
    if (r < 0) return r;
    if (done == total) return total;
  }
}

// Takes up to n bytes for sending and says how many, for a connection whose
// writers must be able to give up: what is taken is kept, and goes out now or
// with a later call. It waits only while what an earlier call took hasn't gone,
// and then takes nothing if it is cancelled or runs out of time, which leaves
// the connection as it was. With n of 0 it sends the rest and returns 0.
RT_NOINLINE int64_t rt_tls_push(void *conn, const uint8_t *p, int64_t n, int64_t deadline) {
  rt_tls *t = conn;
  int64_t r = rt_tls_handshake(t, deadline);
  if (r < 0) return r;
  for (;;) {
    rt_mutex_lock(&t->lock);
    uint32_t seq = rt_io_seq(t->fd, 1), rseq = rt_io_seq(t->fd, 0);
    r = t->broken ? t->broken : t->closed ? -EPIPE : flush_out(t);
    if (r == 0 && n > 0) {
      r = seal(t, p, n);
      if (r >= 0) {
        int64_t f = flush_out(t);
        if (f < 0 && f != AGAIN_WRITE) r = f, t->cut = true;
        unlock_and_wake(t, r < 0, true);
        return r;
      }
    }
    if (r == AGAIN_READ) {  // OpenSSL has only part of a message
      int64_t in = t->rend < 0 ? t->rend : pull(t);
      if (in == AGAIN_READ) {
        if ((r = wait_for(t, 0, rseq, deadline)) < 0) return r;
        continue;
      }
      if (in == 0) in = TLS_CUT;
      if (in < 0) t->rend = in, t->cut = true;
      unlock_and_wake(t, true, in < 0);
      if (in < 0) return in;
      continue;
    }
    if (r == AGAIN_WRITE) {
      int fd = t->fd;
      ++t->wwait;
      rt_mutex_unlock(&t->lock);
      int w = rt_io_wait(fd, 1, seq, deadline);
      rt_mutex_lock(&t->lock);
      --t->wwait;
      rt_mutex_unlock(&t->lock);
      if (w < 0) return w;
      continue;
    }
    if (r < 0) t->cut = true;
    unlock_and_wake(t, r < 0, true);
    return r;
  }
}

// Tells the other end that no more is coming.
RT_NOINLINE int64_t rt_tls_close_write(void *conn, int64_t deadline) {
  rt_tls *t = conn;
  int64_t r = rt_tls_handshake(t, deadline);
  if (r < 0) return r;
  for (;;) {
    rt_mutex_lock(&t->lock);
    uint32_t seq = rt_io_seq(t->fd, 1), rseq = rt_io_seq(t->fd, 0);
    if (!t->broken && !t->cut && !t->closed) {
      o.ERR_clear_error();
      // With a message half read, OpenSSL would refuse to say goodbye.
      int s = o.SSL_is_init_finished(t->ssl) ? 1 : o.SSL_do_handshake(t->ssl);
      if (s != 1 && o.SSL_get_error(t->ssl, s) == SSL_ERROR_WANT_READ) {
        if ((r = rest(t, rseq, deadline)) < 0) return r;
        continue;
      }
      if (s != 1 || o.SSL_shutdown(t->ssl) < 0) fail(t);
      o.ERR_clear_error();
      t->closed = true;
    }
    bool cut = t->cut;
    r = t->broken ? t->broken : flush_out(t);
    if (r == AGAIN_WRITE) {
      if ((r = wait_for(t, 1, seq, deadline)) < 0) return r;
      continue;
    }
    unlock_and_wake(t, false, true);
    // Fails if the other end has left already, which is no concern here.
    if (r == 0) shutdown(t->fd, SHUT_WR);
    return r == 0 && cut ? TLS_CUT : r;  // a write failed before
  }
}

// No task is using it any more. The descriptor is closed after this.
RT_NOINLINE void rt_tls_free(void *conn) {
  rt_tls *t = conn;
  if (atomic_load(&t->ready) && !t->broken && !t->cut) {
    if (!t->closed || t->unsent || o.BIO_ctrl(t->out, BIO_CTRL_PENDING, 0, NULL) > 0)
      rt_tls_close_write(t, rt_deadline(5000000000));
  } else if (t->broken && shutdown(t->fd, SHUT_WR) == 0) {
    // Closing with unread input resets the connection, and the other end may
    // then never see the alert.
    char junk[4096];
    for (int i = 0; i < 64 && recv(t->fd, junk, sizeof junk, 0) > 0; i++) {
    }
  }
  o.SSL_free(t->ssl);
  rt_tls_ctx_release(t->ctx);
  free(t->unsent);
  free(t);
}

// Whether an idle connection can be used again: open, and nothing to read.
RT_NOINLINE bool rt_tls_alive(void *conn) {
  rt_tls *t = conn;
  uint8_t c;
  if (!atomic_load(&t->ready)) return false;
  rt_mutex_lock(&t->lock);
  bool ok = !t->cut && !t->closed && take(t, &c, 1, true) == AGAIN_READ;
  rt_mutex_unlock(&t->lock);
  return ok;
}

// Copies a text: 0 why the connection failed, 1 the cipher suite, 2 the
// protocol agreed on, 3 the name the client asked for.
RT_NOINLINE int64_t rt_tls_text(void *conn, int64_t what, uint8_t *out, int64_t cap) {
  rt_tls *t = conn;
  const char *s = NULL;
  unsigned int n = 0;
  rt_mutex_lock(&t->lock);
  if (what == 0) s = t->err;
  if (what == 1 && t->done) s = o.SSL_CIPHER_standard_name(o.SSL_get_current_cipher(t->ssl));
  if (what == 2) o.SSL_get0_alpn_selected(t->ssl, (const unsigned char **)&s, &n);
  else if (what == 3 && !(t->ctx->flags & CTX_SERVER)) s = t->host;
  else if (what == 3) s = o.SSL_get_servername(t->ssl, TLSEXT_NAMETYPE_host_name);
  if (s && what != 2) n = (unsigned)strlen(s);
  if (!s) n = 0;
  if (n > cap) n = (unsigned)cap;
  if (n) memcpy(out, s, n);
  rt_mutex_unlock(&t->lock);
  return n;
}

// 0x0303 or 0x0304; 0 before the handshake is done.
int64_t rt_tls_version(void *conn) {
  rt_tls *t = conn;
  rt_mutex_lock(&t->lock);
  int64_t v = t->done ? o.SSL_version(t->ssl) : 0;
  rt_mutex_unlock(&t->lock);
  return v;
}

// ---- AES-256-GCM, for std crypto/aead ----

// Feeds n bytes through, in pieces that fit OpenSSL's int. out is NULL for the
// additional data.
static bool gcm_update(EVP_CIPHER_CTX *c, const uint8_t *in, int64_t n, uint8_t *out) {
  while (n > 0) {
    int k = n > 1 << 30 ? 1 << 30 : (int)n, made = 0;
    if (!o.EVP_CipherUpdate(c, out, &made, in, k) || made != k) return false;
    in += k;
    n -= k;
    if (out) out += k;
  }
  return true;
}

// Encrypts or decrypts in[0..n] into out with a 32 byte key and a 12 byte
// nonce. tag, of 16 bytes, is written when sealing and checked when opening.
// 1 on success, 0 if the tag is wrong, -1 with the reason in err otherwise. out
// is cleared unless the result is 1.
RT_NOINLINE int64_t rt_aead_gcm(bool seal, const uint8_t *key, const uint8_t *nonce, const uint8_t *ad,
                                int64_t ad_len, const uint8_t *in, int64_t n, uint8_t *out, uint8_t *tag,
                                char *err) {
  if (!tls_load(err)) return -1;
  o.ERR_clear_error();
  EVP_CIPHER_CTX *c = o.EVP_CIPHER_CTX_new();
  if (!c) rt_panic_msg("out of memory");
  int64_t result = -1;
  uint8_t none[16];  // the last step writes nothing with GCM, but takes a buffer
  int made = 0;
  if (o.EVP_CipherInit_ex(c, o.EVP_aes_256_gcm(), NULL, key, nonce, seal) && gcm_update(c, ad, ad_len, NULL) &&
      gcm_update(c, in, n, out) && (seal || o.EVP_CIPHER_CTX_ctrl(c, EVP_CTRL_AEAD_SET_TAG, 16, tag))) {
    if (o.EVP_CipherFinal_ex(c, none, &made) != 1) result = seal ? -1 : 0;
    else if (!seal || o.EVP_CIPHER_CTX_ctrl(c, EVP_CTRL_AEAD_GET_TAG, 16, tag)) result = 1;
  }
  if (result < 0) ossl_error(err, "OpenSSL could not do AES-256-GCM");
  o.ERR_clear_error();
  o.EVP_CIPHER_CTX_free(c);  // clears the key schedule
  if (result != 1 && n > 0) o.OPENSSL_cleanse(out, (size_t)n);
  return result;
}

// Clears memory in a way that is not optimised away.
RT_NOINLINE void rt_cleanse(uint8_t *p, int64_t n) {
  memset(p, 0, (size_t)n);
  __asm__ volatile("" : : "r"(p) : "memory");
}
