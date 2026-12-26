package io.github.leandro74.coreview.net

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject

@Serializable
data class ThresholdsView(
    @SerialName("late_after_seconds") val lateAfterSeconds: Long = 0,
    @SerialName("unresponsive_after_seconds") val unresponsiveAfterSeconds: Long = 0,
    @SerialName("alert_after_seconds") val alertAfterSeconds: Long = 0,
)

@Serializable
data class ReportView(
    @SerialName("boot_id") val bootId: String = "",
    @SerialName("agent_start_id") val agentStartId: String = "",
    @SerialName("seq") val seq: Long = 0,
    @SerialName("collected_at") val collectedAt: String = "",
    @SerialName("ingested_at") val ingestedAt: String = "",
    @SerialName("uptime_seconds") val uptimeSeconds: Long = 0,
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
data class DeviceStateView(
    @SerialName("id") val id: String,
    @SerialName("name") val name: String,
    @SerialName("fingerprint") val fingerprint: String = "",
    @SerialName("device_class") val deviceClass: String = "notebook_desktop",
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("revoked_at") val revokedAt: String? = null,
    @SerialName("last_seen_at") val lastSeenAt: String? = null,
    @SerialName("contact_state") val contactState: String = "unknown_never_seen",
    @SerialName("contact_since") val contactSince: String = "",
    @SerialName("cause") val cause: String = "unknown",
    @SerialName("cause_confidence") val causeConfidence: String = "none",
    @SerialName("maintenance_active") val maintenanceActive: Boolean = false,
    @SerialName("flapping") val flapping: Boolean = false,
    @SerialName("expected_interval_seconds") val expectedIntervalSeconds: Int = 1,
    @SerialName("thresholds") val thresholds: ThresholdsView = ThresholdsView(),
    @SerialName("latest_report") val latestReport: ReportView? = null,
)

@Serializable
data class TimelineEventView(
    @SerialName("id") val id: String,
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("type") val type: String,
    @SerialName("at") val at: String,
    @SerialName("cause") val cause: String? = null,
    @SerialName("confidence") val confidence: String? = null,
    @SerialName("data") val data: JsonObject? = null,
)

@Serializable
data class IncidentView(
    @SerialName("id") val id: String,
    @SerialName("fingerprint") val fingerprint: String = "",
    @SerialName("rule_id") val ruleId: String? = null,
    @SerialName("rule_name") val ruleName: String = "",
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("dimension") val dimension: String = "",
    @SerialName("metric") val metric: String? = null,
    @SerialName("severity") val severity: String = "info",
    @SerialName("state") val state: String = "firing",
    @SerialName("first_seen_at") val firstSeenAt: String = "",
    @SerialName("last_seen_at") val lastSeenAt: String = "",
    @SerialName("value") val value: Double? = null,
    @SerialName("acked_at") val ackedAt: String? = null,
    @SerialName("snooze_until") val snoozeUntil: String? = null,
    @SerialName("snooze_reason") val snoozeReason: String? = null,
    @SerialName("silence_until") val silenceUntil: String? = null,
    @SerialName("silence_reason") val silenceReason: String? = null,
)

@Serializable
data class ViewerConfig(
    @SerialName("report_interval_seconds") val reportIntervalSeconds: Int = 1,
)

@Serializable
data class ViewerLoginRequest(
    @SerialName("username") val username: String,
    @SerialName("password") val password: String,
    @SerialName("scope") val scope: String = "viewer",
)

@Serializable
data class ViewerLoginResponse(
    @SerialName("username") val username: String,
    @SerialName("via") val via: String = "",
    @SerialName("scope") val scope: String = "",
    @SerialName("token") val token: String = "",
    @SerialName("expires_at") val expiresAt: String = "",
)

@Serializable
data class MeResponse(
    @SerialName("username") val username: String,
    @SerialName("via") val via: String = "",
    @SerialName("scope") val scope: String = "",
)

@Serializable
data class ApiErrorBody(
    @SerialName("error") val error: String = "",
)
