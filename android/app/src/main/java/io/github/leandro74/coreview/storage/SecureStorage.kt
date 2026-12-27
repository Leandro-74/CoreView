package io.github.leandro74.coreview.storage

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import java.security.KeyStore
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

object KeystoreCipher {
    private const val ANDROID_KEYSTORE = "AndroidKeyStore"
    private const val KEY_ALIAS = "coreview_master_aes_v1"
    private const val TRANSFORMATION = "AES/GCM/NoPadding"
    private const val GCM_TAG_BITS = 128

    @Synchronized
    private fun getOrCreateKey(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        val existing = ks.getKey(KEY_ALIAS, null) as? SecretKey
        if (existing != null) return existing

        val gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
        val spec = KeyGenParameterSpec.Builder(
            KEY_ALIAS,
            KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
        )
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .setRandomizedEncryptionRequired(true)
            .build()
        gen.init(spec)
        return gen.generateKey()
    }

    fun encryptToBase64(plain: ByteArray): String {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
        val iv = cipher.iv
        val ciphertext = cipher.doFinal(plain)
        val combined = ByteArray(1 + iv.size + ciphertext.size)
        combined[0] = iv.size.toByte()
        System.arraycopy(iv, 0, combined, 1, iv.size)
        System.arraycopy(ciphertext, 0, combined, 1 + iv.size, ciphertext.size)
        return Base64.getEncoder().encodeToString(combined)
    }

    fun decryptFromBase64(encoded: String): ByteArray? {
        return runCatching {
            val combined = Base64.getDecoder().decode(encoded)
            if (combined.size < 2) return null
            val ivLen = combined[0].toInt() and 0xFF
            if (ivLen <= 0 || combined.size <= 1 + ivLen) return null
            val iv = combined.copyOfRange(1, 1 + ivLen)
            val ciphertext = combined.copyOfRange(1 + ivLen, combined.size)
            val cipher = Cipher.getInstance(TRANSFORMATION)
            cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(), GCMParameterSpec(GCM_TAG_BITS, iv))
            cipher.doFinal(ciphertext)
        }.getOrNull()
    }
}

data class EnrolledDevice(
    val deviceId: String,
    val fingerprint: String,
    val serverUrl: String,
    val allowPlaintextHttp: Boolean,
    val deviceName: String,
)

data class SavedViewerSession(
    val serverUrl: String,
    val allowPlaintextHttp: Boolean,
    val username: String,
    val expiresAt: String,
    val hasToken: Boolean,
)

data class AgentDiagnostics(
    val fgsEnabled: Boolean,
    val serverIntervalSeconds: Int,
    val lastReportAt: String?,
    val lastError: String?,
    val seq: Long,
)

class AgentStateStore(context: Context) {
    private val prefs = context.applicationContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    fun saveEnrollment(
        deviceId: String,
        fingerprint: String,
        serverUrl: String,
        allowPlaintextHttp: Boolean,
        deviceName: String,
        seed: ByteArray,
        intervalSeconds: Int,
    ) {
        val encSeed = KeystoreCipher.encryptToBase64(seed)
        prefs.edit()
            .putString(KEY_DEVICE_ID, deviceId)
            .putString(KEY_FINGERPRINT, fingerprint)
            .putString(KEY_SERVER_URL, serverUrl)
            .putBoolean(KEY_ALLOW_HTTP, allowPlaintextHttp)
            .putString(KEY_DEVICE_NAME, deviceName)
            .putString(KEY_ENC_SEED, encSeed)
            .putInt(KEY_SERVER_INTERVAL, intervalSeconds.coerceIn(1, 3600))
            .remove(KEY_LAST_ERROR)
            .apply()
    }

    fun loadEnrolledDevice(): EnrolledDevice? {
        val id = prefs.getString(KEY_DEVICE_ID, null) ?: return null
        val fp = prefs.getString(KEY_FINGERPRINT, null) ?: return null
        val srv = prefs.getString(KEY_SERVER_URL, null) ?: return null
        val encSeed = prefs.getString(KEY_ENC_SEED, null) ?: return null
        if (encSeed.isBlank()) return null
        return EnrolledDevice(
            deviceId = id,
            fingerprint = fp,
            serverUrl = srv,
            allowPlaintextHttp = prefs.getBoolean(KEY_ALLOW_HTTP, false),
            deviceName = prefs.getString(KEY_DEVICE_NAME, "") ?: "",
        )
    }

    fun loadSeed(): ByteArray? {
        val enc = prefs.getString(KEY_ENC_SEED, null) ?: return null
        return KeystoreCipher.decryptFromBase64(enc)
    }

    fun clearEnrollment() {
        prefs.edit()
            .remove(KEY_DEVICE_ID)
            .remove(KEY_FINGERPRINT)
            .remove(KEY_SERVER_URL)
            .remove(KEY_ALLOW_HTTP)
            .remove(KEY_DEVICE_NAME)
            .remove(KEY_ENC_SEED)
            .remove(KEY_SEQ)
            .remove(KEY_LAST_REPORT_AT)
            .remove(KEY_LAST_ERROR)
            .apply()
    }

    @Synchronized
    fun nextSeq(): Long {
        val next = prefs.getLong(KEY_SEQ, 0L) + 1L
        prefs.edit().putLong(KEY_SEQ, next).apply()
        return next
    }

    fun recordSendSuccess(atIso: String, intervalSeconds: Int) {
        prefs.edit()
            .putString(KEY_LAST_REPORT_AT, atIso)
            .putInt(KEY_SERVER_INTERVAL, intervalSeconds.coerceIn(1, 3600))
            .remove(KEY_LAST_ERROR)
            .apply()
    }

    fun recordSendError(message: String) {
        prefs.edit().putString(KEY_LAST_ERROR, message.take(240)).apply()
    }

    fun setFgsEnabled(enabled: Boolean) {
        prefs.edit().putBoolean(KEY_FGS_ENABLED, enabled).apply()
    }

    fun isFgsEnabled(): Boolean = prefs.getBoolean(KEY_FGS_ENABLED, false)

    fun diagnostics(): AgentDiagnostics = AgentDiagnostics(
        fgsEnabled = prefs.getBoolean(KEY_FGS_ENABLED, false),
        serverIntervalSeconds = prefs.getInt(KEY_SERVER_INTERVAL, 60).coerceIn(1, 3600),
        lastReportAt = prefs.getString(KEY_LAST_REPORT_AT, null),
        lastError = prefs.getString(KEY_LAST_ERROR, null),
        seq = prefs.getLong(KEY_SEQ, 0L),
    )

    fun saveViewerSession(
        serverUrl: String,
        allowPlaintextHttp: Boolean,
        username: String,
        expiresAt: String,
        token: String,
    ) {
        val encTok = KeystoreCipher.encryptToBase64(token.toByteArray(Charsets.UTF_8))
        prefs.edit()
            .putString(KEY_VIEWER_SERVER, serverUrl)
            .putBoolean(KEY_VIEWER_ALLOW_HTTP, allowPlaintextHttp)
            .putString(KEY_VIEWER_USER, username)
            .putString(KEY_VIEWER_EXPIRES, expiresAt)
            .putString(KEY_ENC_VIEWER_TOKEN, encTok)
            .apply()
    }

    fun loadViewerSession(): SavedViewerSession? {
        val srv = prefs.getString(KEY_VIEWER_SERVER, null) ?: return null
        val user = prefs.getString(KEY_VIEWER_USER, null) ?: return null
        val encTok = prefs.getString(KEY_ENC_VIEWER_TOKEN, null)
        return SavedViewerSession(
            serverUrl = srv,
            allowPlaintextHttp = prefs.getBoolean(KEY_VIEWER_ALLOW_HTTP, false),
            username = user,
            expiresAt = prefs.getString(KEY_VIEWER_EXPIRES, "") ?: "",
            hasToken = !encTok.isNullOrBlank(),
        )
    }

    fun loadViewerToken(): String? {
        val enc = prefs.getString(KEY_ENC_VIEWER_TOKEN, null) ?: return null
        val bytes = KeystoreCipher.decryptFromBase64(enc) ?: return null
        val s = String(bytes, Charsets.UTF_8)
        return s.ifBlank { null }
    }

    fun clearViewerSession() {
        prefs.edit()
            .remove(KEY_VIEWER_SERVER)
            .remove(KEY_VIEWER_ALLOW_HTTP)
            .remove(KEY_VIEWER_USER)
            .remove(KEY_VIEWER_EXPIRES)
            .remove(KEY_ENC_VIEWER_TOKEN)
            .apply()
    }

    companion object {
        private const val PREFS_NAME = "coreview_agent_prefs"
        private const val KEY_DEVICE_ID = "device_id"
        private const val KEY_FINGERPRINT = "fingerprint"
        private const val KEY_SERVER_URL = "server_url"
        private const val KEY_ALLOW_HTTP = "allow_plaintext_http"
        private const val KEY_DEVICE_NAME = "device_name"
        private const val KEY_ENC_SEED = "enc_seed_b64"
        private const val KEY_SEQ = "seq"
        private const val KEY_FGS_ENABLED = "fgs_enabled"
        private const val KEY_SERVER_INTERVAL = "server_interval_seconds"
        private const val KEY_LAST_REPORT_AT = "last_report_at"
        private const val KEY_LAST_ERROR = "last_error"

        private const val KEY_VIEWER_SERVER = "viewer_server_url"
        private const val KEY_VIEWER_ALLOW_HTTP = "viewer_allow_http"
        private const val KEY_VIEWER_USER = "viewer_username"
        private const val KEY_VIEWER_EXPIRES = "viewer_expires_at"
        private const val KEY_ENC_VIEWER_TOKEN = "enc_viewer_token_b64"
    }
}
