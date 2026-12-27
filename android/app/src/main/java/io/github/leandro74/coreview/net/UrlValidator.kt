package io.github.leandro74.coreview.net

import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

object UrlValidator {
    fun isLoopbackHost(host: String): Boolean {
        val clean = host.trim().removePrefix("[").removeSuffix("]")
        if (clean.equals("localhost", ignoreCase = true)) return true
        if (
            clean.equals("::1", ignoreCase = true) ||
            clean.equals("0:0:0:0:0:0:0:1", ignoreCase = true) ||
            clean.equals("0000:0000:0000:0000:0000:0000:0000:0001", ignoreCase = true)
        ) {
            return true
        }
        val parts = clean.split('.')
        if (parts.size != 4) return false
        val octets = parts.map { part ->
            if (part.isEmpty() || part.length > 3 || !part.all { it in '0'..'9' }) return false
            part.toIntOrNull()?.takeIf { it in 0..255 } ?: return false
        }
        return octets[0] == 127
    }

    fun validateServerUrl(raw: String, allowPlaintextHttp: Boolean): Result<String> {
        val trimmed = raw.trim().trimEnd('/')
        if (trimmed.isEmpty()) {
            return Result.failure(IllegalArgumentException("Server URL is required"))
        }
        val parsed = trimmed.toHttpUrlOrNull()
            ?: return Result.failure(IllegalArgumentException("Invalid server URL (must use https:// or http://)"))
        if (parsed.username.isNotEmpty() || parsed.password.isNotEmpty()) {
            return Result.failure(IllegalArgumentException("Server URL must not include embedded credentials"))
        }
        if (parsed.encodedQuery != null || parsed.encodedFragment != null) {
            return Result.failure(IllegalArgumentException("Server URL must not include a query string or fragment"))
        }
        if (parsed.scheme == "http" && !allowPlaintextHttp && !isLoopbackHost(parsed.host)) {
            return Result.failure(
                IllegalArgumentException(
                    "Refusing plaintext HTTP to non-loopback host ${parsed.host}; use HTTPS or enable LAN plaintext HTTP explicitly"
                )
            )
        }
        val normalized = buildString {
            append(parsed.scheme)
            append("://")
            if (parsed.host.contains(':')) {
                append('[')
                append(parsed.host)
                append(']')
            } else {
                append(parsed.host)
            }
            val defaultPort = if (parsed.scheme == "https") 443 else 80
            if (parsed.port != defaultPort) {
                append(':')
                append(parsed.port)
            }
            val path = parsed.encodedPath.trimEnd('/')
            if (path.isNotEmpty() && path != "/") {
                append(path)
            }
        }
        return Result.success(normalized)
    }
}
