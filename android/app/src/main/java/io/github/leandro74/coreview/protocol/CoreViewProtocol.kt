package io.github.leandro74.coreview.protocol

import io.github.leandro74.coreview.net.UrlValidator
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import org.bouncycastle.crypto.params.Ed25519PrivateKeyParameters
import org.bouncycastle.crypto.signers.Ed25519Signer
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64

object ProtocolConstants {
    const val HEADER_DEVICE_ID = "X-CoreView-Device-Id"
    const val HEADER_TIMESTAMP = "X-CoreView-Timestamp-Unix-Nano"
    const val HEADER_SIGNATURE = "X-CoreView-Signature-Hex"
}

@Serializable
data class Report(
    @SerialName("boot_id") val bootId: String,
    @SerialName("agent_start_id") val agentStartId: String,
    @SerialName("seq") val seq: Long,
    @SerialName("collected_at") val collectedAt: String,
    @SerialName("uptime_seconds") val uptimeSeconds: Long,
    @SerialName("cpu_percent") val cpuPercent: Double? = null,
    @SerialName("memory_percent") val memoryPercent: Double? = null,
    @SerialName("disk_percent") val diskPercent: Double? = null,
    @SerialName("disk_total_bytes") val diskTotalBytes: Long? = null,
    @SerialName("disk_used_bytes") val diskUsedBytes: Long? = null,
    @SerialName("network_rx_bytes") val networkRxBytes: Long? = null,
    @SerialName("network_tx_bytes") val networkTxBytes: Long? = null,
    @SerialName("battery_percent") val batteryPercent: Double? = null,
    @SerialName("load_avg_1") val loadAvg1: Double? = null,
)

@Serializable
data class Ack(
    @SerialName("accepted") val accepted: Boolean,
    @SerialName("duplicate") val duplicate: Boolean = false,
    @SerialName("interval_seconds") val intervalSeconds: Int,
    @SerialName("server_time") val serverTime: String,
)

@Serializable
data class EnrollRequest(
    @SerialName("code") val code: String,
    @SerialName("device_name") val deviceName: String,
    @SerialName("public_key_b64") val publicKeyB64: String,
    @SerialName("signature_b64") val signatureB64: String,
    @SerialName("device_class") val deviceClass: String? = null,
)

@Serializable
data class EnrollResponse(
    @SerialName("device_id") val deviceId: String,
    @SerialName("fingerprint") val fingerprint: String,
    @SerialName("interval_seconds") val intervalSeconds: Int,
    @SerialName("device_class") val deviceClass: String? = null,
)

@Serializable
data class QrEnrollmentPayload(
    @SerialName("server") val server: String,
    @SerialName("code") val code: String,
)

object CoreViewProtocol {
    val json = Json {
        ignoreUnknownKeys = true
        encodeDefaults = false
    }

    fun generateSeed(random: SecureRandom = SecureRandom()): ByteArray {
        val seed = ByteArray(32)
        random.nextBytes(seed)
        return seed
    }

    fun publicKeyBytes(seed: ByteArray): ByteArray {
        require(seed.size == 32) { "Ed25519 seed must be 32 bytes" }
        val priv = Ed25519PrivateKeyParameters(seed, 0)
        return priv.generatePublicKey().encoded
    }

    fun encodePublicKey(pub: ByteArray): String {
        require(pub.size == 32) { "Ed25519 public key must be 32 bytes" }
        return Base64.getEncoder().encodeToString(pub)
    }

    fun fingerprint(pub: ByteArray): String {
        require(pub.size == 32) { "Ed25519 public key must be 32 bytes" }
        return sha256Hex(pub)
    }

    fun canonicalEnrollMessage(code: String, deviceName: String, publicKeyB64: String): ByteArray =
        "coreview-enroll-v1\n$code\n$deviceName\n$publicKeyB64".toByteArray(StandardCharsets.UTF_8)

    fun canonicalIngestMessage(deviceId: String, timestampUnixNano: Long, body: ByteArray): ByteArray {
        val bodyHash = sha256Hex(body)
        return "coreview-ingest-v1\n$deviceId\n$timestampUnixNano\n$bodyHash".toByteArray(StandardCharsets.UTF_8)
    }

    fun signEnroll(seed: ByteArray, code: String, deviceName: String, publicKeyB64: String): String {
        val msg = canonicalEnrollMessage(code, deviceName, publicKeyB64)
        val sig = signRaw(seed, msg)
        return Base64.getEncoder().encodeToString(sig)
    }

    fun signIngest(seed: ByteArray, deviceId: String, timestampUnixNano: Long, body: ByteArray): String {
        val msg = canonicalIngestMessage(deviceId, timestampUnixNano, body)
        val sig = signRaw(seed, msg)
        return sig.toLowerHex()
    }

    fun parseQrPayload(raw: String): QrEnrollmentPayload? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.length > 2048) return null
        return runCatching {
            val payload = json.decodeFromString(QrEnrollmentPayload.serializer(), trimmed)
            val srv = payload.server.trim().trimEnd('/')
            val code = payload.code.trim()
            if (code.isEmpty() || code.length > 256 || code.any { it.isISOControl() }) {
                return@runCatching null
            }
            val validServer = UrlValidator.validateServerUrl(srv, allowPlaintextHttp = true).getOrNull()
                ?: return@runCatching null
            QrEnrollmentPayload(validServer, code)
        }.getOrNull()
    }

    private fun signRaw(seed: ByteArray, message: ByteArray): ByteArray {
        require(seed.size == 32) { "Ed25519 seed must be 32 bytes" }
        val priv = Ed25519PrivateKeyParameters(seed, 0)
        val signer = Ed25519Signer()
        signer.init(true, priv)
        signer.update(message, 0, message.size)
        return signer.generateSignature()
    }

    fun sha256Hex(data: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(data).toLowerHex()
}

private fun ByteArray.toLowerHex(): String =
    joinToString("") { "%02x".format(it) }
