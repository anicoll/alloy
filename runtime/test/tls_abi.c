// Compiles only if tls_openssl.h agrees with OpenSSL's own headers.
#include <openssl/err.h>
#include <openssl/pem.h>
#include <openssl/ssl.h>
#include <openssl/x509v3.h>
#define OSSL_CHECK
#include "../tls_openssl.h"
#define C(name, value) _Static_assert((name) == (value), #name);
OSSL_CONSTS(C)
#define F(ret, name, args) \
  _Static_assert(__builtin_types_compatible_p(ret(*) args, __typeof__(&name)), #name);
OSSL_FUNCS(F)
