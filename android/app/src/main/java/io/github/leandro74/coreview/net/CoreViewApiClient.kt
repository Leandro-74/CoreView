package io.github.leandro74.coreview.net

import io.github.leandro74.coreview.protocol.Ack
import io.github.leandro74.coreview.protocol.CoreViewProtocol
import io.github.leandro74.coreview.protocol.EnrollRequest
import io.github.leandro74.coreview.protocol.EnrollResponse
import io.github.leandro74.coreview.protocol.ProtocolConstants
import io.github.leandro74.coreview.protocol.Report
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.KSerializer
import kotlinx.serialization.builtins.ListSerializer
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.IOException
import java.util.concurrent.TimeUnit

class ApiHttpException(
    val status: Int,
    override val message: String,
) : IOException("HTTP $status: $message")

class CoreViewApiClient(
    private val http: OkHttpClient = defaultClient(),
    private val nanoClock: () -> Long = { System.currentTimeMillis() * 1_000_000L },
) {
    private val json = CoreViewProtocol.json
    private val jsonMediaType = "application/json; charset=utf-8".toMediaType()

    suspend fun enroll(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        code: String,
        deviceName: String,
        seed: ByteArray,
        deviceClass: String = "android_economical",
    ): Result<EnrollResponse> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val pub = CoreViewProtocol.publicKeyBytes(seed)
        val pubB64 = CoreViewProtocol.encodePublicKey(pub)
        val sigB64 = CoreViewProtocol.signEnroll(seed, code, deviceName, pubB64)
        val reqBody = json.encodeToString(
            EnrollRequest.serializer(),
            EnrollRequest(
                code = code,
                deviceName = deviceName,
                publicKeyB64 = pubB64,
                signatureB64 = sigB64,
                deviceClass = deviceClass,
            ),
        )
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/enroll")
            .build()
        val req = Request.Builder()
            .url(url)
            .post(reqBody.toRequestBody(jsonMediaType))
            .build()
        execute(req, EnrollResponse.serializer())
    }

    suspend fun ingest(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        deviceId: String,
        seed: ByteArray,
        report: Report,
    ): Result<Ack> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val bodyBytes = json.encodeToString(Report.serializer(), report).toByteArray()
        val tsNano = nanoClock()
        val sigHex = CoreViewProtocol.signIngest(seed, deviceId, tsNano, bodyBytes)
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/ingest")
            .build()
        val req = Request.Builder()
            .url(url)
            .header(ProtocolConstants.HEADER_DEVICE_ID, deviceId)
            .header(ProtocolConstants.HEADER_TIMESTAMP, tsNano.toString())
            .header(ProtocolConstants.HEADER_SIGNATURE, sigHex)
            .post(bodyBytes.toRequestBody(jsonMediaType))
            .build()
        execute(req, Ack.serializer())
    }

    suspend fun loginViewer(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        username: String,
        password: String,
    ): Result<ViewerLoginResponse> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val body = json.encodeToString(
            ViewerLoginRequest.serializer(),
            ViewerLoginRequest(username = username, password = password, scope = "viewer"),
        )
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/auth/login")
            .build()
        val req = Request.Builder()
            .url(url)
            .post(body.toRequestBody(jsonMediaType))
            .build()
        val resp = execute(req, ViewerLoginResponse.serializer())
        if (resp.scope != "viewer" || resp.token.isBlank()) {
            throw ApiHttpException(502, "Server did not return a viewer-scoped token")
        }
        resp
    }

    suspend fun logoutViewer(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
    ): Result<Unit> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/auth/logout")
            .build()
        val req = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $token")
            .post(ByteArray(0).toRequestBody(null))
            .build()
        executeEmpty(req)
    }

    suspend fun me(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
    ): Result<MeResponse> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/auth/me")
            .build()
        val req = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, MeResponse.serializer())
    }

    suspend fun viewerConfig(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
    ): Result<ViewerConfig> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/viewer/config")
            .build()
        val req = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, ViewerConfig.serializer())
    }

    suspend fun listDevices(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
        state: String? = null,
    ): Result<List<DeviceStateView>> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val b = cleanBase.toHttpUrl().newBuilder().addPathSegments("api/v1/devices")
        if (!state.isNullOrBlank()) b.addQueryParameter("state", state)
        val req = Request.Builder()
            .url(b.build())
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, ListSerializer(DeviceStateView.serializer()))
    }

    private fun requireValidDeviceId(deviceId: String): String {
        require(
            deviceId.isNotBlank() &&
                deviceId == deviceId.trim() &&
                deviceId != "." &&
                deviceId != ".." &&
                deviceId.none { it == '/' || it == '\\' || it == '?' || it == '#' || it == '%' || it.isISOControl() },
        ) {
            "Invalid device ID"
        }
        return deviceId
    }

    suspend fun getDevice(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
        deviceId: String,
    ): Result<DeviceStateView> = runCatching {
        val cleanId = requireValidDeviceId(deviceId)
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val url = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/devices")
            .addPathSegment(cleanId)
            .build()
        val req = Request.Builder()
            .url(url)
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, DeviceStateView.serializer())
    }

    suspend fun getDeviceReports(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
        deviceId: String,
        since: String? = null,
        order: String? = "desc",
        limit: Int? = null,
    ): Result<List<ReportView>> = runCatching {
        val cleanId = requireValidDeviceId(deviceId)
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val b = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/devices")
            .addPathSegment(cleanId)
            .addPathSegment("reports")
        if (!since.isNullOrBlank()) b.addQueryParameter("since", since)
        if (!order.isNullOrBlank()) b.addQueryParameter("order", order)
        if (limit != null) b.addQueryParameter("limit", limit.toString())
        val req = Request.Builder()
            .url(b.build())
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, ListSerializer(ReportView.serializer()))
    }

    suspend fun getDeviceTimeline(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
        deviceId: String,
        since: String? = null,
        order: String? = "desc",
        limit: Int? = null,
    ): Result<List<TimelineEventView>> = runCatching {
        val cleanId = requireValidDeviceId(deviceId)
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val b = cleanBase.toHttpUrl().newBuilder()
            .addPathSegments("api/v1/devices")
            .addPathSegment(cleanId)
            .addPathSegment("timeline")
        if (!since.isNullOrBlank()) b.addQueryParameter("since", since)
        if (!order.isNullOrBlank()) b.addQueryParameter("order", order)
        if (limit != null) b.addQueryParameter("limit", limit.toString())
        val req = Request.Builder()
            .url(b.build())
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, ListSerializer(TimelineEventView.serializer()))
    }

    suspend fun listIncidents(
        baseUrl: String,
        allowPlaintextHttp: Boolean,
        token: String,
        state: String? = null,
        deviceId: String? = null,
        limit: Int? = null,
    ): Result<List<IncidentView>> = runCatching {
        val cleanBase = UrlValidator.validateServerUrl(baseUrl, allowPlaintextHttp).getOrThrow()
        val b = cleanBase.toHttpUrl().newBuilder().addPathSegments("api/v1/incidents")
        if (!state.isNullOrBlank()) b.addQueryParameter("state", state)
        if (!deviceId.isNullOrBlank()) b.addQueryParameter("device_id", deviceId)
        if (limit != null) b.addQueryParameter("limit", limit.toString())
        val req = Request.Builder()
            .url(b.build())
            .header("Authorization", "Bearer $token")
            .get()
            .build()
        execute(req, ListSerializer(IncidentView.serializer()))
    }

    private suspend fun <T> execute(req: Request, serializer: KSerializer<T>): T =
        withContext(Dispatchers.IO) {
            http.newCall(req).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) {
                    val errMsg = runCatching {
                        json.decodeFromString(ApiErrorBody.serializer(), text).error
                    }.getOrDefault("").ifBlank { resp.message.ifBlank { "request failed" } }
                    throw ApiHttpException(resp.code, errMsg)
                }
                json.decodeFromString(serializer, text)
            }
        }

    private suspend fun executeEmpty(req: Request) {
        withContext(Dispatchers.IO) {
            http.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) {
                    val text = resp.body?.string().orEmpty()
                    val errMsg = runCatching {
                        json.decodeFromString(ApiErrorBody.serializer(), text).error
                    }.getOrDefault("").ifBlank { resp.message.ifBlank { "request failed" } }
                    throw ApiHttpException(resp.code, errMsg)
                }
            }
        }
    }

    companion object {
        fun defaultClient(): OkHttpClient =
            OkHttpClient.Builder()
                .followRedirects(false)
                .followSslRedirects(false)
                .connectTimeout(15, TimeUnit.SECONDS)
                .readTimeout(15, TimeUnit.SECONDS)
                .writeTimeout(15, TimeUnit.SECONDS)
                .build()
    }
}
