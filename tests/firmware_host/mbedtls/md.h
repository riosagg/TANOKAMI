#pragma once
// Host vector tests bind the mbedTLS HMAC entry point to Windows CNG.
#include <windows.h>
#include <bcrypt.h>
#include <stddef.h>

constexpr int MBEDTLS_MD_SHA256 = 6;
struct mbedtls_md_info_t {};
inline const mbedtls_md_info_t *mbedtls_md_info_from_type(int type) {
  static const mbedtls_md_info_t sha256{};
  return type == MBEDTLS_MD_SHA256 ? &sha256 : nullptr;
}

inline int mbedtls_md_hmac(const mbedtls_md_info_t *, const unsigned char *key, size_t keySize,
                          const unsigned char *input, size_t inputSize, unsigned char *output) {
  BCRYPT_ALG_HANDLE provider = nullptr;
  BCRYPT_HASH_HANDLE hash = nullptr;
  NTSTATUS status = BCryptOpenAlgorithmProvider(&provider, BCRYPT_SHA256_ALGORITHM, nullptr,
                                                BCRYPT_ALG_HANDLE_HMAC_FLAG);
  if (status >= 0)
    status = BCryptCreateHash(provider, &hash, nullptr, 0, const_cast<unsigned char *>(key),
                              static_cast<ULONG>(keySize), 0);
  if (status >= 0)
    status = BCryptHashData(hash, const_cast<unsigned char *>(input), static_cast<ULONG>(inputSize), 0);
  if (status >= 0) status = BCryptFinishHash(hash, output, 32, 0);
  if (hash) BCryptDestroyHash(hash);
  if (provider) BCryptCloseAlgorithmProvider(provider, 0);
  return status >= 0 ? 0 : -1;
}
