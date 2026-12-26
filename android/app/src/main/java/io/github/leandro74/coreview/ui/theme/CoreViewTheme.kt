package io.github.leandro74.coreview.ui.theme

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color
import io.github.leandro74.coreview.net.DeviceStateView
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale

enum class ThemeMode { SYSTEM, LIGHT, DARK }

object CoreViewColors {
    val StatusOnlineLight = Color(0xFF3F7D58)
    val StatusOnlineDark = Color(0xFF64AB7F)
    val StatusLateLight = Color(0xFF9E6E2E)
    val StatusLateDark = Color(0xFFCC964B)
    val StatusUnresponsiveLight = Color(0xFFA84B4B)
    val StatusUnresponsiveDark = Color(0xFFCF6B6B)
    val StatusPausedLight = Color(0xFF547091)
    val StatusPausedDark = Color(0xFF7C9BC2)
    val StatusMutedLight = Color(0xFF6E6E6E)
    val StatusMutedDark = Color(0xFF8C8C8C)
}

private val LightColors = lightColorScheme(
    primary = Color(0xFF4B6FA5),
    onPrimary = Color(0xFFF5F5F5),
    primaryContainer = Color(0xFFDCE5F2),
    onPrimaryContainer = Color(0xFF1C1C1C),
    secondary = Color(0xFF547091),
    onSecondary = Color(0xFFF5F5F5),
    background = Color(0xFFF3F3F3),
    onBackground = Color(0xFF1C1C1C),
    surface = Color(0xFFFAFAFA),
    onSurface = Color(0xFF1C1C1C),
    surfaceVariant = Color(0xFFE7E7E7),
    onSurfaceVariant = Color(0xFF575757),
    outline = Color(0x291C1C1C),
    error = Color(0xFFA84B4B),
    onError = Color(0xFFF5F5F5),
)

private val DarkColors = darkColorScheme(
    primary = Color(0xFF6B90C7),
    onPrimary = Color(0xFF1A1A1A),
    primaryContainer = Color(0xFF2B384A),
    onPrimaryContainer = Color(0xFFE8E8E8),
    secondary = Color(0xFF7C9BC2),
    onSecondary = Color(0xFF1A1A1A),
    background = Color(0xFF1C1C1C),
    onBackground = Color(0xFFE8E8E8),
    surface = Color(0xFF242424),
    onSurface = Color(0xFFE8E8E8),
    surfaceVariant = Color(0xFF191919),
    onSurfaceVariant = Color(0xFFA6A6A6),
    outline = Color(0x2BE8E8E8),
    error = Color(0xFFCF6B6B),
    onError = Color(0xFF1A1A1A),
)

@Composable
fun CoreViewTheme(
    mode: ThemeMode = ThemeMode.SYSTEM,
    content: @Composable () -> Unit,
) {
    val dark = when (mode) {
        ThemeMode.SYSTEM -> isSystemInDarkTheme()
        ThemeMode.LIGHT -> false
        ThemeMode.DARK -> true
    }
    MaterialTheme(
        colorScheme = if (dark) DarkColors else LightColors,
        content = content,
    )
}

fun statusColor(contactState: String, dark: Boolean): Color = when (contactState) {
    "online" -> if (dark) CoreViewColors.StatusOnlineDark else CoreViewColors.StatusOnlineLight
    "late" -> if (dark) CoreViewColors.StatusLateDark else CoreViewColors.StatusLateLight
    "unresponsive" -> if (dark) CoreViewColors.StatusUnresponsiveDark else CoreViewColors.StatusUnresponsiveLight
    "paused_expected" -> if (dark) CoreViewColors.StatusPausedDark else CoreViewColors.StatusPausedLight
    else -> if (dark) CoreViewColors.StatusMutedDark else CoreViewColors.StatusMutedLight
}

object UiFormat {
    private val clockFmt = DateTimeFormatter.ofPattern("HH:mm").withZone(ZoneId.systemDefault())
    private val dateTimeFmt = DateTimeFormatter.ofPattern("MMM d, HH:mm:ss", Locale.getDefault())
        .withZone(ZoneId.systemDefault())

    fun clock(iso: String?): String {
        if (iso.isNullOrBlank()) return "—"
        return runCatching { clockFmt.format(Instant.parse(iso)) }.getOrDefault("—")
    }

    fun dateTime(iso: String?): String {
        if (iso.isNullOrBlank()) return "—"
        return runCatching { dateTimeFmt.format(Instant.parse(iso)) }.getOrDefault("—")
    }

    fun relative(iso: String?): String {
        if (iso.isNullOrBlank()) return "never"
        return runCatching {
            val sec = Duration.between(Instant.parse(iso), Instant.now()).seconds.coerceAtLeast(0)
            when {
                sec < 5 -> "just now"
                sec < 60 -> "${sec}s ago"
                sec < 3600 -> "${sec / 60}m ago"
                sec < 86400 -> "${sec / 3600}h ago"
                else -> "${sec / 86400}d ago"
            }
        }.getOrDefault("—")
    }

    fun durationSeconds(sec: Long?): String {
        if (sec == null || sec < 0) return "—"
        return when {
            sec < 60 -> "${sec}s"
            sec < 3600 -> "${sec / 60}m ${sec % 60}s"
            sec < 86400 -> "${sec / 3600}h ${(sec % 3600) / 60}m"
            else -> "${sec / 86400}d ${(sec % 86400) / 3600}h"
        }
    }

    fun percent(value: Double?): String =
        if (value == null) "Not reported" else String.format(Locale.US, "%.1f%%", value)

    fun bytes(value: Long?): String {
        if (value == null || value < 0) return "Not reported"
        var v = value.toDouble()
        val units = arrayOf("B", "KiB", "MiB", "GiB", "TiB")
        var idx = 0
        while (v >= 1024.0 && idx < units.lastIndex) {
            v /= 1024.0
            idx++
        }
        return if (idx == 0) "$value B" else String.format(Locale.US, "%.1f %s", v, units[idx])
    }

    fun contactStateLabel(state: String): String = when (state) {
        "online" -> "Online"
        "late" -> "Late"
        "unresponsive" -> "Unresponsive"
        "paused_expected" -> "Maintenance"
        "gracefully_off" -> "Offline (graceful)"
        "unknown_never_seen" -> "Never seen"
        "retired" -> "Retired"
        else -> state
    }

    fun honestBanner(dev: DeviceStateView): String {
        val since = clock(dev.contactSince)
        return when (dev.contactState) {
            "online" -> "Online — last report ${relative(dev.lastSeenAt)}"
            "late" -> "Late — overdue since $since"
            "unresponsive" -> {
                if (dev.cause.isBlank() || dev.cause == "unknown") {
                    "Unresponsive since $since — cause unknown"
                } else {
                    "Unresponsive since $since — ${dev.cause} (${dev.causeConfidence})"
                }
            }
            "paused_expected" -> "Planned maintenance since $since"
            "gracefully_off" -> "Signed off at $since"
            "retired" -> "Retired at ${dateTime(dev.revokedAt ?: dev.contactSince)}"
            else -> "Enrolled — waiting for first report"
        }
    }
}
