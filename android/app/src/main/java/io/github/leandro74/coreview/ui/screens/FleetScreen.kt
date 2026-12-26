package io.github.leandro74.coreview.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import io.github.leandro74.coreview.R
import io.github.leandro74.coreview.net.DeviceStateView
import io.github.leandro74.coreview.ui.CoreViewUiState
import io.github.leandro74.coreview.ui.theme.ThemeMode
import io.github.leandro74.coreview.ui.theme.UiFormat
import io.github.leandro74.coreview.ui.theme.statusColor

@Composable
fun FleetScreen(
    state: CoreViewUiState,
    onRefresh: () -> Unit,
    onSelectDevice: (String) -> Unit,
) {
    val dark = when (state.themeMode) {
        ThemeMode.SYSTEM -> isSystemInDarkTheme()
        ThemeMode.LIGHT -> false
        ThemeMode.DARK -> true
    }
    val total = state.devices.size
    val online = state.devices.count { it.contactState == "online" }
    val attention = state.devices.count { it.contactState == "late" || it.contactState == "unresponsive" }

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
                    .padding(top = 12.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column {
                    Text(stringResource(R.string.fleet_title), style = MaterialTheme.typography.headlineSmall)
                    Text(
                        stringResource(R.string.fleet_cadence, state.intervalSeconds),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                IconButton(onClick = onRefresh) {
                    Icon(Icons.Default.Refresh, contentDescription = stringResource(R.string.action_refresh))
                }
            }
        }

        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                StatChip(stringResource(R.string.stat_total), total.toString(), Modifier.weight(1f))
                StatChip(stringResource(R.string.stat_online), online.toString(), Modifier.weight(1f))
                StatChip(stringResource(R.string.stat_attention), attention.toString(), Modifier.weight(1f))
                StatChip(stringResource(R.string.stat_alerts), state.firingCount.toString(), Modifier.weight(1f))
            }
        }

        if (state.devices.isEmpty()) {
            item {
                Card(
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(20.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(stringResource(R.string.fleet_empty_title), style = MaterialTheme.typography.titleMedium)
                        Text(
                            stringResource(R.string.fleet_empty_desc),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
        } else {
            items(state.devices, key = { it.id }) { dev ->
                DeviceSummaryCard(dev = dev, dark = dark, onClick = { onSelectDevice(dev.id) })
            }
        }
    }
}

@Composable
private fun StatChip(label: String, value: String, modifier: Modifier = Modifier) {
    Card(
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        modifier = modifier,
    ) {
        Column(modifier = Modifier.padding(10.dp)) {
            Text(label, style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(value, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
        }
    }
}

@Composable
private fun DeviceSummaryCard(
    dev: DeviceStateView,
    dark: Boolean,
    onClick: () -> Unit,
) {
    val context = LocalContext.current
    val dotColor = statusColor(dev.contactState, dark)
    val lastReport = if (dev.lastSeenAt != null) {
        stringResource(R.string.device_last_report, UiFormat.relative(context, dev.lastSeenAt))
    } else {
        stringResource(R.string.device_no_reports)
    }
    Card(
        colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(14.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(dev.name, style = MaterialTheme.typography.titleMedium)
                Text(
                    "${UiFormat.deviceClassLabel(context, dev.deviceClass)} · $lastReport",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            Surface(
                shape = CircleShape,
                color = dotColor.copy(alpha = 0.14f),
            ) {
                Row(
                    modifier = Modifier.padding(horizontal = 10.dp, vertical = 5.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Box(
                        modifier = Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(dotColor),
                    )
                    Text(
                        text = UiFormat.contactStateLabel(context, dev.contactState),
                        style = MaterialTheme.typography.labelSmall,
                        color = dotColor,
                    )
                }
            }
        }
    }
}
