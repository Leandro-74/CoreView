package io.github.leandro74.coreview.ui.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import io.github.leandro74.coreview.ui.CoreViewUiState
import io.github.leandro74.coreview.ui.theme.UiFormat

@Composable
fun IncidentsScreen(
    state: CoreViewUiState,
    onSelectFilter: (String) -> Unit,
    onRefresh: () -> Unit,
    onOpenWebAdmin: () -> Unit,
) {
    val devicesById = state.devices.associateBy({ it.id }, { it.name })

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
                Column(modifier = Modifier.weight(1f)) {
                    Text("Incidents", style = MaterialTheme.typography.headlineSmall)
                    Text(
                        "Read-only view. Ack, snooze, silence, and alert rules live in Web Admin.",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                IconButton(onClick = onRefresh) {
                    Icon(Icons.Default.Refresh, contentDescription = "Refresh")
                }
            }
        }

        item {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                listOf("all" to "All", "firing" to "Firing", "pending" to "Pending", "resolved" to "Resolved")
                    .forEach { (key, label) ->
                        FilterChip(
                            selected = state.incidentFilter == key,
                            onClick = { onSelectFilter(key) },
                            label = { Text(label) },
                        )
                    }
            }
        }

        item {
            OutlinedButton(
                onClick = onOpenWebAdmin,
                modifier = Modifier.fillMaxWidth(),
            ) {
                Icon(Icons.AutoMirrored.Filled.OpenInNew, contentDescription = null)
                Text("  Open Web Admin to Manage Incidents & Rules")
            }
        }

        if (state.incidents.isEmpty()) {
            item {
                Card(
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text(
                        "No incidents match the current filter.",
                        style = MaterialTheme.typography.bodyMedium,
                        modifier = Modifier.padding(16.dp),
                    )
                }
            }
        } else {
            items(state.incidents, key = { it.id }) { inc ->
                Card(
                    colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(
                        modifier = Modifier.padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(4.dp),
                    ) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(
                                "${inc.ruleName} · ${devicesById[inc.deviceId] ?: inc.deviceId}",
                                style = MaterialTheme.typography.titleSmall,
                                modifier = Modifier.weight(1f),
                            )
                            Text(
                                inc.state.uppercase(),
                                style = MaterialTheme.typography.labelSmall,
                                color = if (inc.state == "firing") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.primary,
                            )
                        }
                        Text(
                            "Severity: ${inc.severity} · Since ${UiFormat.dateTime(inc.firstSeenAt)}",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        val notes = buildList {
                            if (!inc.ackedAt.isNullOrBlank()) add("Acknowledged")
                            if (!inc.snoozeUntil.isNullOrBlank()) add("Snoozed until ${UiFormat.dateTime(inc.snoozeUntil)}")
                            if (!inc.silenceUntil.isNullOrBlank()) add("Silenced until ${UiFormat.dateTime(inc.silenceUntil)}")
                        }
                        if (notes.isNotEmpty()) {
                            Text(
                                notes.joinToString(" · "),
                                style = MaterialTheme.typography.labelSmall,
                                color = MaterialTheme.colorScheme.primary,
                            )
                        }
                    }
                }
            }
        }
    }
}
