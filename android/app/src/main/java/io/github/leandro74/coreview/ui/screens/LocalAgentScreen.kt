package io.github.leandro74.coreview.ui.screens

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.QrCodeScanner
import androidx.compose.material3.Button
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import io.github.leandro74.coreview.ui.CoreViewUiState
import io.github.leandro74.coreview.ui.qr.QrScannerDialog
import io.github.leandro74.coreview.ui.theme.UiFormat

@Composable
fun LocalAgentScreen(
    state: CoreViewUiState,
    onEnroll: (String, Boolean, String, String) -> Unit,
    onToggleFgs: (Boolean) -> Unit,
    onReportNow: () -> Unit,
    onResetEnrollment: () -> Unit,
) {
    val context = LocalContext.current
    var showScanner by remember { mutableStateOf(false) }

    val defaultServer = state.enrolledDevice?.serverUrl ?: state.session?.serverUrl ?: "https://"
    val defaultAllowHttp = state.enrolledDevice?.allowPlaintextHttp ?: state.session?.allowPlaintextHttp ?: false

    var serverUrl by remember(defaultServer) { mutableStateOf(defaultServer) }
    var allowHttp by remember(defaultAllowHttp) { mutableStateOf(defaultAllowHttp) }
    var code by remember { mutableStateOf("") }
    var deviceName by remember { mutableStateOf(state.enrolledDevice?.deviceName ?: "") }

    val notifLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestPermission(),
    ) { granted ->
        if (granted) {
            onToggleFgs(true)
        }
    }

    if (showScanner) {
        QrScannerDialog(
            onScanned = { payload ->
                serverUrl = payload.server
                code = payload.code
                if (payload.server.startsWith("http://")) {
                    allowHttp = true
                }
                showScanner = false
            },
            onDismiss = { showScanner = false },
        )
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Text("This Device & Background Service", style = MaterialTheme.typography.headlineSmall)
        Text(
            "Default mode uses WorkManager (15–30 min periodic) and restarts automatically on boot.",
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )

        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("Agent Status", style = MaterialTheme.typography.titleMedium)
                val enrolled = state.enrolledDevice
                if (enrolled == null) {
                    Text(
                        "Not enrolled yet.",
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                } else {
                    Text("Device ID: ${enrolled.deviceId}", style = MaterialTheme.typography.bodySmall)
                    Text("Server: ${enrolled.serverUrl}", style = MaterialTheme.typography.bodySmall)
                    Text("Fingerprint: ${enrolled.fingerprint.take(16)}…", style = MaterialTheme.typography.bodySmall)
                    Text("Pending spool: ${state.pendingSpoolCount}", style = MaterialTheme.typography.bodySmall)
                    Text(
                        "Last report: ${state.agentDiagnostics.lastReportAt?.let { UiFormat.dateTime(it) } ?: "none yet"}",
                        style = MaterialTheme.typography.bodySmall,
                    )
                    if (!state.agentDiagnostics.lastError.isNullOrBlank()) {
                        Text(
                            "Last error: ${state.agentDiagnostics.lastError}",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                        )
                    }
                    Row(
                        modifier = Modifier.padding(top = 6.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Button(onClick = onReportNow) {
                            Text("Report Now")
                        }
                        OutlinedButton(onClick = onResetEnrollment) {
                            Text("Reset Enrollment")
                        }
                    }
                }
            }
        }

        if (state.enrolledDevice == null) {
            Card(
                colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
                modifier = Modifier.fillMaxWidth(),
            ) {
                Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Text("Enroll This Phone", style = MaterialTheme.typography.titleMedium)
                    OutlinedButton(
                        onClick = { showScanner = true },
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Icon(Icons.Default.QrCodeScanner, contentDescription = null)
                        Text("  Scan QR Code from Web Admin")
                    }

                    OutlinedTextField(
                        value = serverUrl,
                        onValueChange = { serverUrl = it },
                        label = { Text("Server URL") },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    OutlinedTextField(
                        value = code,
                        onValueChange = { code = it },
                        label = { Text("One-Time Pairing Code") },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    OutlinedTextField(
                        value = deviceName,
                        onValueChange = { deviceName = it },
                        label = { Text("Device Name (optional)") },
                        placeholder = { Text("${Build.MANUFACTURER} ${Build.MODEL}") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth(),
                    )

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            "Allow plaintext HTTP on trusted LAN",
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.weight(1f).padding(end = 8.dp),
                        )
                        Switch(checked = allowHttp, onCheckedChange = { allowHttp = it })
                    }

                    if (!state.enrollError.isNullOrBlank()) {
                        Text(state.enrollError, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
                    }

                    Button(
                        onClick = { onEnroll(serverUrl, allowHttp, code, deviceName) },
                        enabled = !state.enrollLoading,
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(if (state.enrollLoading) "Enrolling…" else "Enroll Device")
                    }
                }
            }
        }

        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text("Background Execution Mode", style = MaterialTheme.typography.titleMedium)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                        Text("Persistent Foreground Service (opt-in)", style = MaterialTheme.typography.bodyMedium)
                        Text(
                            "Recommended only for plugged/dedicated phones. Android 15 caps dataSync FGS at 6h/24h.",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    Switch(
                        checked = state.agentDiagnostics.fgsEnabled,
                        onCheckedChange = { next ->
                            if (next && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU &&
                                ContextCompat.checkSelfPermission(context, Manifest.permission.POST_NOTIFICATIONS) !=
                                PackageManager.PERMISSION_GRANTED
                            ) {
                                notifLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                            } else {
                                onToggleFgs(next)
                            }
                        },
                    )
                }

                OutlinedButton(
                    onClick = {
                        val intent = Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS).apply {
                            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        }
                        runCatching { context.startActivity(intent) }.onFailure {
                            val appIntent = Intent(
                                Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                Uri.fromParts("package", context.packageName, null),
                            ).apply { addFlags(Intent.FLAG_ACTIVITY_NEW_TASK) }
                            runCatching { context.startActivity(appIntent) }
                        }
                    },
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Text("Open Battery Optimization Settings")
                }
            }
        }
    }
}
