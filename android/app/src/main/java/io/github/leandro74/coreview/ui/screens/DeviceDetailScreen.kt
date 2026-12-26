package io.github.leandro74.coreview.ui.screens

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import io.github.leandro74.coreview.R
import io.github.leandro74.coreview.net.TimelineEventView
import io.github.leandro74.coreview.ui.CoreViewUiState
import io.github.leandro74.coreview.ui.theme.ThemeMode
import io.github.leandro74.coreview.ui.theme.UiFormat
import io.github.leandro74.coreview.ui.theme.statusColor
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive

@Composable
fun DeviceDetailScreen(
    state: CoreViewUiState,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onSelectWindow: (String) -> Unit,
) {
    val context = LocalContext.current
    val dev = state.selectedDevice ?: state.devices.find { it.id == state.selectedDeviceId }
    val dark = when (state.themeMode) {
        ThemeMode.SYSTEM -> isSystemInDarkTheme()
        ThemeMode.LIGHT -> false
        ThemeMode.DARK -> true
    }

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        item {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = stringResource(R.string.action_back))
                    }
                    Column {
                        Text(dev?.name ?: stringResource(R.string.detail_default_title), style = MaterialTheme.typography.titleLarge)
                        if (dev != null) {
                            Text(
                                UiFormat.deviceClassLabel(context, dev.deviceClass),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
                IconButton(onClick = onRefresh) {
                    Icon(Icons.Default.Refresh, contentDescription = stringResource(R.string.action_refresh))
                }
            }
        }

        if (dev != null) {
            item {
                val tone = statusColor(dev.contactState, dark)
                Card(
                    colors = CardDefaults.cardColors(containerColor = tone.copy(alpha = 0.14f)),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        text = UiFormat.honestBanner(context, dev),
                        color = tone,
                        style = MaterialTheme.typography.bodyMedium,
                        fontWeight = FontWeight.Medium,
                        modifier = Modifier.padding(14.dp),
                    )
                }
            }

            val rep = dev.latestReport
            item {
                if (rep == null) {
                    Card(
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            stringResource(R.string.detail_no_telemetry),
                            style = MaterialTheme.typography.bodyMedium,
                            modifier = Modifier.padding(16.dp),
                        )
                    }
                } else {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            val cpuSub = if (dev.deviceClass.startsWith("android_") && rep.cpuPercent == null) {
                                stringResource(R.string.kpi_cpu_android_restricted)
                            } else {
                                null
                            }
                            KpiTile(
                                label = stringResource(R.string.kpi_cpu),
                                value = UiFormat.percent(context, rep.cpuPercent),
                                modifier = Modifier.weight(1f),
                                subtitle = cpuSub,
                            )
                            KpiTile(stringResource(R.string.kpi_memory), UiFormat.percent(context, rep.memoryPercent), Modifier.weight(1f))
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            KpiTile(stringResource(R.string.kpi_disk), UiFormat.percent(context, rep.diskPercent), Modifier.weight(1f))
                            KpiTile(stringResource(R.string.kpi_battery), UiFormat.percent(context, rep.batteryPercent), Modifier.weight(1f))
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            KpiTile(stringResource(R.string.kpi_uptime), UiFormat.durationSeconds(rep.uptimeSeconds), Modifier.weight(1f))
                            KpiTile(stringResource(R.string.kpi_rx_total), UiFormat.bytes(context, rep.networkRxBytes), Modifier.weight(1f))
                        }
                    }
                }
            }

            item {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    listOf("15m", "1h", "6h", "24h").forEach { win ->
                        FilterChip(
                            selected = state.reportsWindow == win,
                            onClick = { onSelectWindow(win) },
                            label = { Text(win) },
                        )
                    }
                }
            }

            val cpuSeries = state.reports.mapNotNull { it.cpuPercent }
            val memSeries = state.reports.mapNotNull { it.memoryPercent }
            val diskSeries = state.reports.mapNotNull { it.diskPercent }
            val battSeries = state.reports.mapNotNull { it.batteryPercent }

            if (cpuSeries.isNotEmpty()) {
                item { MetricSparkChart(stringResource(R.string.chart_cpu), cpuSeries) }
            }
            if (memSeries.isNotEmpty()) {
                item { MetricSparkChart(stringResource(R.string.chart_memory), memSeries) }
            }
            if (diskSeries.isNotEmpty()) {
                item { MetricSparkChart(stringResource(R.string.chart_disk), diskSeries) }
            }
            if (battSeries.isNotEmpty()) {
                item { MetricSparkChart(stringResource(R.string.chart_battery), battSeries) }
            }

            item {
                Text(
                    stringResource(R.string.timeline_heading),
                    style = MaterialTheme.typography.titleMedium,
                    modifier = Modifier.padding(top = 4.dp),
                )
            }

            if (state.timeline.isEmpty()) {
                item {
                    Card(
                        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            stringResource(R.string.timeline_empty),
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.padding(16.dp),
                        )
                    }
                }
            } else {
                items(state.timeline.reversed().take(25), key = { it.id }) { ev ->
                    TimelineEventCard(ev)
                }
            }
        }
    }
}

@Composable
private fun KpiTile(
    label: String,
    value: String,
    modifier: Modifier = Modifier,
    subtitle: String? = null,
) {
    Card(
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        modifier = modifier,
    ) {
        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(value, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
            if (!subtitle.isNullOrBlank()) {
                Text(subtitle, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

@Composable
private fun MetricSparkChart(title: String, values: List<Double>) {
    val context = LocalContext.current
    val accent = MaterialTheme.colorScheme.primary
    val min = values.minOrNull() ?: 0.0
    val avg = values.average()
    val max = values.maxOrNull() ?: 0.0

    Card(
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(title, style = MaterialTheme.typography.titleSmall)
                Text(
                    stringResource(
                        R.string.chart_summary,
                        UiFormat.percent(context, min),
                        UiFormat.percent(context, avg),
                        UiFormat.percent(context, max),
                    ),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }

            Canvas(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(110.dp),
            ) {
                val lo = 0.0
                val hi = 100.0
                val w = size.width
                val h = size.height
                if (values.size == 1) {
                    val y = h - (((values[0] - lo) / (hi - lo)).toFloat().coerceIn(0f, 1f) * h)
                    drawCircle(color = accent, radius = 6f, center = Offset(w / 2f, y))
                    return@Canvas
                }
                val linePath = Path()
                val fillPath = Path()
                values.forEachIndexed { idx, v ->
                    val x = (idx.toFloat() / (values.size - 1).toFloat()) * w
                    val y = h - (((v - lo) / (hi - lo)).toFloat().coerceIn(0f, 1f) * h)
                    if (idx == 0) {
                        linePath.moveTo(x, y)
                        fillPath.moveTo(x, h)
                        fillPath.lineTo(x, y)
                    } else {
                        linePath.lineTo(x, y)
                        fillPath.lineTo(x, y)
                    }
                }
                fillPath.lineTo(w, h)
                fillPath.close()

                drawPath(
                    path = fillPath,
                    brush = Brush.verticalGradient(
                        colors = listOf(accent.copy(alpha = 0.25f), accent.copy(alpha = 0.01f)),
                    ),
                )
                drawPath(
                    path = linePath,
                    color = accent,
                    style = Stroke(width = 4f, cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
            }
        }
    }
}

@Composable
private fun TimelineEventCard(ev: TimelineEventView) {
    val segCause = ev.data?.get("segment_cause")?.jsonPrimitive?.contentOrNull ?: ev.cause
    val segConf = ev.data?.get("segment_confidence")?.jsonPrimitive?.contentOrNull ?: ev.confidence
    val reason = ev.data?.get("reason")?.jsonPrimitive?.contentOrNull

    Card(
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(ev.type, style = MaterialTheme.typography.titleSmall)
                Text(
                    UiFormat.dateTime(ev.at),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            if (!segCause.isNullOrBlank() || !reason.isNullOrBlank()) {
                val detail = buildString {
                    if (!segCause.isNullOrBlank()) {
                        append(segCause)
                        if (!segConf.isNullOrBlank() && segConf != "none") {
                            append(" ($segConf)")
                        }
                    }
                    if (!reason.isNullOrBlank()) {
                        if (isNotEmpty()) append(" · ")
                        append(reason)
                    }
                }
                Text(
                    text = detail,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
    }
}
