// The part of OpenSSL 3 that tls.c uses (for TLS and for crypto/aead), declared here so that building a
// program needs no OpenSSL headers. test/tls_abi.c checks all of it against the
// real ones.
#ifndef ALLOY_TLS_OPENSSL_H
#define ALLOY_TLS_OPENSSL_H
#include <stddef.h>
#include <stdint.h>

typedef struct ssl_st SSL;
typedef struct ssl_ctx_st SSL_CTX;
typedef struct ssl_method_st SSL_METHOD;
typedef struct ssl_cipher_st SSL_CIPHER;
typedef struct bio_st BIO;
typedef struct bio_method_st BIO_METHOD;
typedef struct x509_st X509;
typedef struct x509_store_st X509_STORE;
typedef struct x509_store_ctx_st X509_STORE_CTX;
typedef struct X509_VERIFY_PARAM_st X509_VERIFY_PARAM;
typedef struct evp_pkey_st EVP_PKEY;
typedef struct evp_cipher_st EVP_CIPHER;
typedef struct evp_cipher_ctx_st EVP_CIPHER_CTX;
typedef struct engine_st ENGINE;
typedef struct ossl_init_settings_st OPENSSL_INIT_SETTINGS;
typedef struct stack_st OPENSSL_STACK;
struct stack_st_X509;

#define OSSL_CONSTS(C)                  \
  C(SSL_ERROR_WANT_READ, 2)             \
  C(SSL_ERROR_ZERO_RETURN, 6)           \
  C(SSL_VERIFY_NONE, 0)                 \
  C(SSL_VERIFY_PEER, 1)                 \
  C(SSL_OP_NO_TICKET, 1u << 14)         \
  C(SSL_OP_NO_COMPRESSION, 1u << 17)    \
  C(SSL_OP_NO_RENEGOTIATION, 1u << 30)  \
  C(SSL_MODE_RELEASE_BUFFERS, 16)       \
  C(SSL_SESS_CACHE_OFF, 0)              \
  C(SSL_CTRL_MODE, 33)                  \
  C(SSL_CTRL_SET_SESS_CACHE_MODE, 44)   \
  C(SSL_CTRL_SET_TLSEXT_HOSTNAME, 55)   \
  C(SSL_CTRL_SET_MIN_PROTO_VERSION, 123) \
  C(SSL_CTRL_GET_MIN_PROTO_VERSION, 130) \
  C(SSL_KEY_UPDATE_NOT_REQUESTED, 0)    \
  C(TLSEXT_NAMETYPE_host_name, 0)       \
  C(SSL_TLSEXT_ERR_OK, 0)               \
  C(SSL_TLSEXT_ERR_ALERT_FATAL, 2)      \
  C(OPENSSL_NPN_NEGOTIATED, 1)          \
  C(OPENSSL_INIT_NO_ATEXIT, 0x80000)    \
  C(TLS1_2_VERSION, 0x0303)             \
  C(TLS1_3_VERSION, 0x0304)             \
  C(BIO_CTRL_PENDING, 10)               \
  C(ERR_LIB_PEM, 9)                     \
  C(PEM_R_NO_START_LINE, 108)           \
  C(SSL_R_HTTP_REQUEST, 156)            \
  C(SSL_R_PACKET_LENGTH_TOO_LONG, 198)  \
  C(SSL_R_WRONG_VERSION_NUMBER, 267)    \
  C(SSL_AD_REASON_OFFSET, 1000)         \
  C(X509_V_OK, 0)                       \
  C(X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT, 2)          \
  C(X509_V_ERR_CERT_NOT_YET_VALID, 9)                 \
  C(X509_V_ERR_CERT_HAS_EXPIRED, 10)                  \
  C(X509_V_ERR_DEPTH_ZERO_SELF_SIGNED_CERT, 18)       \
  C(X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN, 19)         \
  C(X509_V_ERR_UNABLE_TO_GET_ISSUER_CERT_LOCALLY, 20) \
  C(X509_V_ERR_UNABLE_TO_VERIFY_LEAF_SIGNATURE, 21)   \
  C(X509_V_ERR_HOSTNAME_MISMATCH, 62)                 \
  C(X509_V_ERR_IP_ADDRESS_MISMATCH, 64)               \
  C(X509_V_FLAG_PARTIAL_CHAIN, 0x80000)               \
  C(X509_CHECK_FLAG_NO_PARTIAL_WILDCARDS, 0x4)        \
  C(X509_CHECK_FLAG_NEVER_CHECK_SUBJECT, 0x20)        \
  C(EVP_CTRL_AEAD_GET_TAG, 0x10)                      \
  C(EVP_CTRL_AEAD_SET_TAG, 0x11)

#ifndef OSSL_CHECK  // the check has the real ones
#define C(name, value) name = (int)(value),
enum { OSSL_CONSTS(C) };
#undef C
#endif

// Those of libcrypto are found through libssl, which depends on it.
#define OSSL_FUNCS(F)                                                                          \
  F(unsigned long, OpenSSL_version_num, (void))                                                \
  F(int, OPENSSL_init_ssl, (uint64_t, const OPENSSL_INIT_SETTINGS *))                          \
  F(void, OPENSSL_cleanse, (void *, size_t))                                                   \
  F(unsigned long, ERR_get_error, (void))                                                      \
  F(unsigned long, ERR_peek_last_error, (void))                                                \
  F(void, ERR_clear_error, (void))                                                             \
  F(const char *, ERR_reason_error_string, (unsigned long))                                    \
  F(BIO *, BIO_new, (const BIO_METHOD *))                                                      \
  F(BIO *, BIO_new_mem_buf, (const void *, int))                                               \
  F(const BIO_METHOD *, BIO_s_mem, (void))                                                     \
  F(int, BIO_free, (BIO *))                                                                    \
  F(int, BIO_read, (BIO *, void *, int))                                                       \
  F(int, BIO_write, (BIO *, const void *, int))                                                \
  F(long, BIO_ctrl, (BIO *, int, long, void *))                                                \
  F(X509 *, PEM_read_bio_X509, (BIO *, X509 **, int (*)(char *, int, int, void *), void *))    \
  F(EVP_PKEY *, PEM_read_bio_PrivateKey,                                                       \
    (BIO *, EVP_PKEY **, int (*)(char *, int, int, void *), void *))                           \
  F(void, EVP_PKEY_free, (EVP_PKEY *))                                                         \
  F(OPENSSL_STACK *, OPENSSL_sk_new_null, (void))                                              \
  F(int, OPENSSL_sk_push, (OPENSSL_STACK *, const void *))                                     \
  F(void *, OPENSSL_sk_pop, (OPENSSL_STACK *))                                                 \
  F(void, OPENSSL_sk_free, (OPENSSL_STACK *))                                                  \
  F(void, X509_free, (X509 *))                                                                 \
  F(int, X509_check_private_key, (const X509 *, const EVP_PKEY *))                             \
  F(int, X509_check_host, (X509 *, const char *, size_t, unsigned int, char **))               \
  F(const char *, X509_get_default_cert_file, (void))                                          \
  F(const char *, X509_get_default_cert_file_env, (void))                                      \
  F(const char *, X509_verify_cert_error_string, (long))                                       \
  F(X509_STORE *, X509_STORE_new, (void))                                                      \
  F(void, X509_STORE_free, (X509_STORE *))                                                     \
  F(int, X509_STORE_add_cert, (X509_STORE *, X509 *))                                          \
  F(int, X509_STORE_set_flags, (X509_STORE *, unsigned long))                                  \
  F(int, X509_STORE_set_default_paths, (X509_STORE *))                                         \
  F(int, X509_STORE_load_file, (X509_STORE *, const char *))                                   \
  F(int, X509_VERIFY_PARAM_set1_host, (X509_VERIFY_PARAM *, const char *, size_t))             \
  F(int, X509_VERIFY_PARAM_set1_ip, (X509_VERIFY_PARAM *, const unsigned char *, size_t))      \
  F(void, X509_VERIFY_PARAM_set_hostflags, (X509_VERIFY_PARAM *, unsigned int))                \
  F(const SSL_METHOD *, TLS_method, (void))                                                    \
  F(SSL_CTX *, SSL_CTX_new, (const SSL_METHOD *))                                              \
  F(void, SSL_CTX_free, (SSL_CTX *))                                                           \
  F(long, SSL_CTX_ctrl, (SSL_CTX *, int, long, void *))                                        \
  F(uint64_t, SSL_CTX_set_options, (SSL_CTX *, uint64_t))                                      \
  F(int, SSL_CTX_set_num_tickets, (SSL_CTX *, size_t))                                         \
  F(int, SSL_CTX_set_cipher_list, (SSL_CTX *, const char *))                                   \
  F(void, SSL_CTX_set_verify, (SSL_CTX *, int, int (*)(int, X509_STORE_CTX *)))                \
  F(void, SSL_CTX_set1_cert_store, (SSL_CTX *, X509_STORE *))                                  \
  F(int, SSL_CTX_use_cert_and_key,                                                             \
    (SSL_CTX *, X509 *, EVP_PKEY *, struct stack_st_X509 *, int))                              \
  F(void, SSL_CTX_set_cert_cb, (SSL_CTX *, int (*)(SSL *, void *), void *))                    \
  F(int, SSL_CTX_set_alpn_protos, (SSL_CTX *, const unsigned char *, unsigned int))            \
  F(void, SSL_CTX_set_alpn_select_cb,                                                          \
    (SSL_CTX *,                                                                                \
     int (*)(SSL *, const unsigned char **, unsigned char *, const unsigned char *,            \
             unsigned int, void *),                                                            \
     void *))                                                                                  \
  F(int, SSL_select_next_proto,                                                                \
    (unsigned char **, unsigned char *, const unsigned char *, unsigned int,                   \
     const unsigned char *, unsigned int))                                                     \
  F(SSL *, SSL_new, (SSL_CTX *))                                                               \
  F(void, SSL_free, (SSL *))                                                                   \
  F(long, SSL_ctrl, (SSL *, int, long, void *))                                                \
  F(void, SSL_set_bio, (SSL *, BIO *, BIO *))                                                  \
  F(void, SSL_set_connect_state, (SSL *))                                                      \
  F(void, SSL_set_accept_state, (SSL *))                                                       \
  F(X509_VERIFY_PARAM *, SSL_get0_param, (SSL *))                                              \
  F(int, SSL_use_cert_and_key, (SSL *, X509 *, EVP_PKEY *, struct stack_st_X509 *, int))       \
  F(int, SSL_do_handshake, (SSL *))                                                            \
  F(int, SSL_is_init_finished, (const SSL *))                                                  \
  F(int, SSL_get_error, (const SSL *, int))                                                    \
  F(int, SSL_read_ex, (SSL *, void *, size_t, size_t *))                                       \
  F(int, SSL_peek_ex, (SSL *, void *, size_t, size_t *))                                       \
  F(int, SSL_write_ex, (SSL *, const void *, size_t, size_t *))                                \
  F(int, SSL_shutdown, (SSL *))                                                                \
  F(int, SSL_key_update, (SSL *, int))                                                         \
  F(int, SSL_has_pending, (const SSL *))                                                       \
  F(long, SSL_get_verify_result, (const SSL *))                                                \
  F(X509 *, SSL_get1_peer_certificate, (const SSL *))                                          \
  F(const char *, SSL_get_servername, (const SSL *, int))                                      \
  F(X509 *, SSL_get_certificate, (const SSL *))                                                \
  F(int, SSL_version, (const SSL *))                                                           \
  F(const SSL_CIPHER *, SSL_get_current_cipher, (const SSL *))                                 \
  F(const char *, SSL_CIPHER_standard_name, (const SSL_CIPHER *))                              \
  F(void, SSL_get0_alpn_selected, (const SSL *, const unsigned char **, unsigned int *))       \
  F(EVP_CIPHER_CTX *, EVP_CIPHER_CTX_new, (void))                                              \
  F(void, EVP_CIPHER_CTX_free, (EVP_CIPHER_CTX *))                                             \
  F(int, EVP_CIPHER_CTX_ctrl, (EVP_CIPHER_CTX *, int, int, void *))                            \
  F(const EVP_CIPHER *, EVP_aes_256_gcm, (void))                                               \
  F(int, EVP_CipherInit_ex,                                                                    \
    (EVP_CIPHER_CTX *, const EVP_CIPHER *, ENGINE *, const unsigned char *,                    \
     const unsigned char *, int))                                                              \
  F(int, EVP_CipherUpdate,                                                                     \
    (EVP_CIPHER_CTX *, unsigned char *, int *, const unsigned char *, int))                    \
  F(int, EVP_CipherFinal_ex, (EVP_CIPHER_CTX *, unsigned char *, int *))
#endif
