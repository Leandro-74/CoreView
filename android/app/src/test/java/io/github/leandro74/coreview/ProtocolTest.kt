package io.github.leandro74.coreview

import io.github.leandro74.coreview.protocol.CoreViewProtocol
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import java.nio.charset.StandardCharsets

class ProtocolTest {
    @Test
    fun ed25519VectorsMatchGoImplementation() {
        val seed = ByteArray(32) { (it + 1).toByte() }
        val pub = CoreViewProtocol.publicKeyBytes(seed)
        val pubB64 = CoreViewProtocol.encodePublicKey(pub)
        val fp = CoreViewProtocol.fingerprint(pub)

        assertEquals("ebVWLo/mVPlAeLES6KmLp5AfhTrmlb7X4OORC60ElmQ=", pubB64)
        assertEquals("65b60673d6ed884bf01c2c222d82ada0740f29ac3355d6a925c81f17f47a27b8", fp)

        val enrollSig = CoreViewProtocol.signEnroll(seed, "test-code", "pixel-test", pubB64)
        assertEquals(
            "cuLhQpaPfpD1ZdyU/1GPjUn2nbFfLhBgK79v4i9qU+e1k6+IhCPnAnWaYWeAALbpL+8CWQsuawbF4R/8FhsUDQ==",
            enrollSig,
        )

        val body = """{"boot_id":"b1","agent_start_id":"s1","seq":1,"collected_at":"2026-12-26T12:00:00Z","uptime_seconds":42}"""
            .toByteArray(StandardCharsets.UTF_8)
        val ingestSig = CoreViewProtocol.signIngest(seed, "dev-123", 1735200000000000000L, body)
        assertEquals(
            "e8f6917324ca4bdc98ff7644efcf0d66774ee940dd5f088145b4e8df7ba8dc594a1e5f2cd00414fea39d432af46d6ee324d64811c18031db5554de7f0f93da09",
            ingestSig,
        )
    }

    @Test
    fun parseQrPayloadHandlesValidAndInvalidInputs() {
        val valid = CoreViewProtocol.parseQrPayload("""{"server":"https://cv.example.com/","code":"abc123"}""")
        assertEquals("https://cv.example.com", valid?.server)
        assertEquals("abc123", valid?.code)

        assertNull(CoreViewProtocol.parseQrPayload("not-json"))
        assertNull(CoreViewProtocol.parseQrPayload("""{"server":"","code":"abc"}"""))
        assertNull(CoreViewProtocol.parseQrPayload("""{"server":"https://cv.example.com"}"""))
        assertNull(CoreViewProtocol.parseQrPayload("""{"server":"ftp://cv.example.com","code":"abc"}"""))
        assertNull(CoreViewProtocol.parseQrPayload("""{"server":"https://u:p@cv.example.com","code":"abc"}"""))
        assertNull(CoreViewProtocol.parseQrPayload("""{"server":"https://cv.example.com","code":"a\nbc"}"""))
        assertNull(CoreViewProtocol.parseQrPayload("""{"server":"https://cv.example.com","code":"${"a".repeat(2500)}"}"""))
    }
}
