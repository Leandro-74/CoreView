package io.github.leandro74.coreview

import io.github.leandro74.coreview.net.ApiHttpException
import io.github.leandro74.coreview.net.CoreViewApiClient
import io.github.leandro74.coreview.protocol.ProtocolConstants
import io.github.leandro74.coreview.protocol.Report
import kotlinx.coroutines.test.runTest
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test

class CoreViewApiClientTest {
    private lateinit var server: MockWebServer
    private lateinit var client: CoreViewApiClient

    @Before
    fun setUp() {
        server = MockWebServer()
        server.start()
        client = CoreViewApiClient(nanoClock = { 1735200000000000000L })
    }

    @After
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun viewerLoginBearerConfigAndForbiddenErrors() = runTest {
        val base = server.url("/").toString().trimEnd('/')

        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"username":"op","via":"session","scope":"viewer","token":"vtok-1","expires_at":"2027-01-25T00:00:00Z"}"""),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"report_interval_seconds":10}"""),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(403)
                .setBody("""{"error":"admin access required"}"""),
        )

        val login = client.loginViewer(base, true, "op", "CoreView-Pass1!").getOrThrow()
        assertEquals("vtok-1", login.token)
        assertEquals("viewer", login.scope)

        val loginReq = server.takeRequest()
        assertTrue(loginReq.body.readUtf8().contains(""""scope":"viewer""""))

        val cfg = client.viewerConfig(base, true, login.token).getOrThrow()
        assertEquals(10, cfg.reportIntervalSeconds)
        val cfgReq = server.takeRequest()
        assertEquals("Bearer vtok-1", cfgReq.getHeader("Authorization"))

        val err = client.listDevices(base, true, login.token).exceptionOrNull() as ApiHttpException
        assertEquals(403, err.status)
        assertEquals("admin access required", err.message)
    }

    @Test
    fun signedIngestSendsRequiredHeaders() = runTest {
        val base = server.url("/").toString().trimEnd('/')
        val seed = ByteArray(32) { (it + 1).toByte() }
        server.enqueue(
            MockResponse()
                .setResponseCode(200)
                .setBody("""{"accepted":true,"interval_seconds":5,"server_time":"2026-12-26T12:00:00Z"}"""),
        )

        val rep = Report(
            bootId = "b1",
            agentStartId = "s1",
            seq = 1,
            collectedAt = "2026-12-26T12:00:00Z",
            uptimeSeconds = 42,
        )
        val ack = client.ingest(base, true, "dev-123", seed, rep).getOrThrow()
        assertEquals(5, ack.intervalSeconds)

        val req = server.takeRequest()
        assertEquals("dev-123", req.getHeader(ProtocolConstants.HEADER_DEVICE_ID))
        assertEquals("1735200000000000000", req.getHeader(ProtocolConstants.HEADER_TIMESTAMP))
        assertEquals(128, req.getHeader(ProtocolConstants.HEADER_SIGNATURE)?.length)
    }

    @Test
    fun enrollSendsDeviceClassHint() = runTest {
        val base = server.url("/").toString().trimEnd('/')
        val seed = ByteArray(32) { (it + 1).toByte() }
        server.enqueue(
            MockResponse()
                .setResponseCode(201)
                .setBody("""{"device_id":"dev-1","fingerprint":"fp-1","interval_seconds":5,"device_class":"android_economical"}"""),
        )
        server.enqueue(
            MockResponse()
                .setResponseCode(201)
                .setBody("""{"device_id":"dev-2","fingerprint":"fp-2","interval_seconds":5,"device_class":"android_fgs"}"""),
        )

        val defaultResp = client.enroll(base, true, "code-1", "Pixel", seed).getOrThrow()
        assertEquals("android_economical", defaultResp.deviceClass)
        val req1 = server.takeRequest().body.readUtf8()
        assertTrue(req1.contains(""""device_class":"android_economical""""))

        val fgsResp = client.enroll(base, true, "code-2", "Pixel", seed, "android_fgs").getOrThrow()
        assertEquals("android_fgs", fgsResp.deviceClass)
        val req2 = server.takeRequest().body.readUtf8()
        assertTrue(req2.contains(""""device_class":"android_fgs""""))
    }

    @Test
    fun rejectsUnsafeDeviceId() = runTest {
        val base = server.url("/").toString().trimEnd('/')
        assertTrue(client.getDevice(base, true, "tok", "..").isFailure)
        assertTrue(client.getDevice(base, true, "tok", "a/b").isFailure)
        assertTrue(client.getDeviceReports(base, true, "tok", "dev?x=1").isFailure)
        assertTrue(client.getDeviceTimeline(base, true, "tok", " ").isFailure)
    }
}
