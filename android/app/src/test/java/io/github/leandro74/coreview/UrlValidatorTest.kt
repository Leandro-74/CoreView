package io.github.leandro74.coreview

import io.github.leandro74.coreview.net.UrlValidator
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class UrlValidatorTest {
    @Test
    fun validatesHttpsLoopbackAndExplicitOptIn() {
        assertEquals(
            "https://monitor.example.com",
            UrlValidator.validateServerUrl("https://monitor.example.com/", false).getOrThrow(),
        )
        assertEquals(
            "http://127.0.0.1:8080",
            UrlValidator.validateServerUrl("http://127.0.0.1:8080/", false).getOrThrow(),
        )
        assertEquals(
            "http://localhost:8080",
            UrlValidator.validateServerUrl("http://localhost:8080", false).getOrThrow(),
        )

        assertEquals(
            "http://[::1]:8080",
            UrlValidator.validateServerUrl("http://[::1]:8080", false).getOrThrow(),
        )
        assertTrue(UrlValidator.isLoopbackHost("127.0.0.2"))
        assertTrue(UrlValidator.isLoopbackHost("LOCALHOST"))
        assertTrue(!UrlValidator.isLoopbackHost("127.0.0.999"))
        assertTrue(!UrlValidator.isLoopbackHost("localhost.example.com"))

        assertTrue(UrlValidator.validateServerUrl("http://192.168.1.25:8080", false).isFailure)
        assertEquals(
            "http://192.168.1.25:8080",
            UrlValidator.validateServerUrl("http://192.168.1.25:8080/", true).getOrThrow(),
        )

        assertTrue(UrlValidator.validateServerUrl("ftp://example.com", true).isFailure)
        assertTrue(UrlValidator.validateServerUrl("https://user:pass@example.com", false).isFailure)
        assertTrue(UrlValidator.validateServerUrl("https://example.com?q=1", false).isFailure)
        assertTrue(UrlValidator.validateServerUrl("https://example.com#frag", false).isFailure)
    }
}
