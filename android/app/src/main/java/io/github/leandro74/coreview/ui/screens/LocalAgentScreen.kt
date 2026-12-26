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
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import io.github.leandro74.coreview.R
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
        Text(stringResource(R.string.agent_title), style = MaterialTheme.typography.headlineSmall)
        Text(
            stringResource(R.string.agent_subtitle),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )

        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(stringResource(R.string.agent_status_title), style = MaterialTheme.typography.titleMedium)
                val enrolled = state.enrolledDevice
                if (enrolled == null) {
                    Text(
                        stringResource(R.string.agent_not_enrolled),
                        style = MaterialTheme.typography.bodyMedium,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                } else {
                    Text(stringResource(R.string.agent_device_id, enrolled.deviceId), style = MaterialTheme.typography.bodySmall)
                    Text(stringResource(R.string.agent_server, enrolled.serverUrl), style = MaterialTheme.typography.bodySmall)
                    Text(stringResource(R.string.agent_fingerprint, enrolled.fingerprint.take(16)), style = MaterialTheme.typography.bodySmall)
                    Text(stringResource(R.string.agent_pending_spool, state.pendingSpoolCount), style = MaterialTheme.typography.bodySmall)
                    Text(
                        stringResource(
                            R.string.agent_last_report,
                            state.agentDiagnostics.lastReportAt?.let { UiFormat.dateTime(it) }
                                ?: stringResource(R.string.agent_none_yet),
                        ),
                        style = MaterialTheme.typography.bodySmall,
                    )
                    if (!state.agentDiagnostics.lastError.isNullOrBlank()) {
                        Text(
                            stringResource(R.string.agent_last_error, state.agentDiagnostics.lastError),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.error,
                        )
                    }
                    Row(
                        modifier = Modifier.padding(top = 6.dp),
                        horizontalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Button(onClick = onReportNow) {
                            Text(stringResource(R.string.action_report_now))
                        }
                        OutlinedButton(onClick = onResetEnrollment) {
                            Text(stringResource(R.string.action_reset_enrollment))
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
                    Text(stringResource(R.string.agent_enroll_title), style = MaterialTheme.typography.titleMedium)
                    OutlinedButton(
                        onClick = { showScanner = true },
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Icon(Icons.Default.QrCodeScanner, contentDescription = null)
                        Text("  " + stringResource(R.string.action_scan_qr))
                    }

                    OutlinedTextField(
                        value = serverUrl,
                        onValueChange = { serverUrl = it },
                        label = { Text(stringResource(R.string.label_server_url)) },
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    OutlinedTextField(
                        value = code,
                        onValueChange = { code = it },
                        label = { Text(stringResource(R.string.label_pairing_code)) },
                        singleLine = true,
                        visualTransformation = PasswordVisualTransformation(),
                        modifier = Modifier.fillMaxWidth(),
                    )

                    OutlinedTextField(
                        value = deviceName,
                        onValueChange = { deviceName = it },
                        label = { Text(stringResource(R.string.label_device_name_opt)) },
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
                            stringResource(R.string.label_allow_http),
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
                        Text(
                            if (state.enrollLoading) {
                                stringResource(R.string.action_enrolling)
                            } else {
                                stringResource(R.string.action_enroll_device)
                            },
                        )
                    }
                }
            }
        }

        Card(
            colors = CardDefaults.cardColors(containerColor = MaterialTheme.colorScheme.surface),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Column(modifier = Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Text(stringResource(R.string.agent_bg_mode_title), style = MaterialTheme.typography.titleMedium)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f).padding(end = 8.dp)) {
                        Text(stringResource(R.string.agent_fgs_title), style = MaterialTheme.typography.bodyMedium)
                        Text(
                            stringResource(R.string.agent_fgs_desc),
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
                    Text(stringResource(R.string.action_battery_opt_settings))
                }
            }
        }
    }
}
