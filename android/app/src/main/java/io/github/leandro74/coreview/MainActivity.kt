package io.github.leandro74.coreview

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.viewModels
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Dashboard
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.PhoneAndroid
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.NavigationBar
import androidx.compose.material3.NavigationBarItem
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import io.github.leandro74.coreview.net.UrlValidator
import io.github.leandro74.coreview.ui.AppTab
import io.github.leandro74.coreview.ui.MainViewModel
import io.github.leandro74.coreview.ui.screens.DeviceDetailScreen
import io.github.leandro74.coreview.ui.screens.FleetScreen
import io.github.leandro74.coreview.ui.screens.IncidentsScreen
import io.github.leandro74.coreview.ui.screens.LocalAgentScreen
import io.github.leandro74.coreview.ui.screens.LoginScreen
import io.github.leandro74.coreview.ui.screens.PreferencesScreen
import io.github.leandro74.coreview.ui.theme.CoreViewTheme

class MainActivity : ComponentActivity() {
    private val vm: MainViewModel by viewModels()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        setContent {
            CoreViewApp(vm = vm)
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun CoreViewApp(vm: MainViewModel) {
    val state by vm.state.collectAsState()
    val context = LocalContext.current
    val lifecycleOwner = LocalLifecycleOwner.current
    val snackbar = remember { SnackbarHostState() }

    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> vm.setForegroundVisible(true)
                Lifecycle.Event.ON_STOP -> vm.setForegroundVisible(false)
                else -> {}
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    LaunchedEffect(state.toastMessage) {
        val msg = state.toastMessage ?: return@LaunchedEffect
        snackbar.showSnackbar(msg)
        vm.clearToast()
    }

    val openWebAdmin: () -> Unit = {
        val raw = state.session?.serverUrl ?: state.enrolledDevice?.serverUrl
        val allowHttp = state.session?.allowPlaintextHttp ?: state.enrolledDevice?.allowPlaintextHttp ?: false
        val valid = raw?.let { UrlValidator.validateServerUrl(it, allowHttp).getOrNull() }
        if (valid != null) {
            val intent = Intent(Intent.ACTION_VIEW, Uri.parse(valid)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            runCatching { context.startActivity(intent) }
        }
    }

    CoreViewTheme(mode = state.themeMode) {
        if (state.booting) {
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator()
            }
            return@CoreViewTheme
        }

        if (state.session == null && state.setupLocalOnly) {
            Scaffold(
                topBar = {
                    TopAppBar(
                        title = { Text(stringResource(R.string.app_name)) },
                        actions = {
                            TextButton(onClick = { vm.setSetupLocalOnly(false) }) {
                                Text(stringResource(R.string.action_back_to_sign_in))
                            }
                        },
                    )
                },
                snackbarHost = { SnackbarHost(snackbar) },
            ) { padding ->
                Box(modifier = Modifier.padding(padding)) {
                    LocalAgentScreen(
                        state = state,
                        onEnroll = vm::enrollDevice,
                        onToggleFgs = vm::setForegroundServiceEnabled,
                        onReportNow = vm::reportNow,
                        onResetEnrollment = vm::resetLocalEnrollment,
                    )
                }
            }
            return@CoreViewTheme
        }

        if (state.session == null) {
            Scaffold(snackbarHost = { SnackbarHost(snackbar) }) { padding ->
                Box(modifier = Modifier.padding(padding)) {
                    LoginScreen(
                        state = state,
                        onLogin = vm::loginViewer,
                        onConfigureDeviceOnly = { vm.setSetupLocalOnly(true) },
                    )
                }
            }
            return@CoreViewTheme
        }

        Scaffold(
            snackbarHost = { SnackbarHost(snackbar) },
            bottomBar = {
                NavigationBar {
                    NavigationBarItem(
                        selected = state.activeTab == AppTab.FLEET,
                        onClick = { vm.setTab(AppTab.FLEET) },
                        icon = { Icon(Icons.Default.Dashboard, contentDescription = null) },
                        label = { Text(stringResource(R.string.nav_fleet)) },
                    )
                    NavigationBarItem(
                        selected = state.activeTab == AppTab.INCIDENTS,
                        onClick = { vm.setTab(AppTab.INCIDENTS) },
                        icon = {
                            BadgedBox(
                                badge = {
                                    if (state.firingCount > 0) {
                                        Badge { Text(state.firingCount.toString()) }
                                    }
                                },
                            ) {
                                Icon(Icons.Default.Notifications, contentDescription = null)
                            }
                        },
                        label = { Text(stringResource(R.string.nav_incidents)) },
                    )
                    NavigationBarItem(
                        selected = state.activeTab == AppTab.LOCAL_AGENT,
                        onClick = { vm.setTab(AppTab.LOCAL_AGENT) },
                        icon = { Icon(Icons.Default.PhoneAndroid, contentDescription = null) },
                        label = { Text(stringResource(R.string.nav_device)) },
                    )
                    NavigationBarItem(
                        selected = state.activeTab == AppTab.PREFERENCES,
                        onClick = { vm.setTab(AppTab.PREFERENCES) },
                        icon = { Icon(Icons.Default.Settings, contentDescription = null) },
                        label = { Text(stringResource(R.string.nav_prefs)) },
                    )
                }
            },
        ) { padding ->
            Box(modifier = Modifier.padding(padding)) {
                when (state.activeTab) {
                    AppTab.FLEET -> {
                        if (state.selectedDeviceId != null) {
                            DeviceDetailScreen(
                                state = state,
                                onBack = { vm.selectDevice(null) },
                                onRefresh = vm::refreshNow,
                                onSelectWindow = vm::setReportsWindow,
                            )
                        } else {
                            FleetScreen(
                                state = state,
                                onRefresh = vm::refreshNow,
                                onSelectDevice = vm::selectDevice,
                            )
                        }
                    }
                    AppTab.INCIDENTS -> IncidentsScreen(
                        state = state,
                        onSelectFilter = vm::setIncidentFilter,
                        onRefresh = vm::refreshNow,
                        onOpenWebAdmin = openWebAdmin,
                    )
                    AppTab.LOCAL_AGENT -> LocalAgentScreen(
                        state = state,
                        onEnroll = vm::enrollDevice,
                        onToggleFgs = vm::setForegroundServiceEnabled,
                        onReportNow = vm::reportNow,
                        onResetEnrollment = vm::resetLocalEnrollment,
                    )
                    AppTab.PREFERENCES -> PreferencesScreen(
                        state = state,
                        onSelectTheme = vm::setThemeMode,
                        onOpenWebAdmin = openWebAdmin,
                        onLogout = vm::logoutViewer,
                    )
                }
            }
        }
    }
}
