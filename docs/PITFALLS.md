# Pitfalls

Curated platform and operational gotchas, root causes, and preventions.

## Android SELinux blocks system-wide CPU counters on stock devices

- **Symptom:** An Android device reports battery, memory, disk, network,
  and uptime normally, while `cpu_percent` and `load_avg_1` stay `null`
  ("Not reported") in telemetry and charts.
- **Cause:** Since Android 8 and increasingly on stock Android 12–15+,
  unprivileged (`untrusted_app`) SELinux policy denies access to
  `/proc/stat`, `/proc/loadavg`, and `/sys/devices/system/cpu/*/cpufreq/*`
  to prevent cross-app side-channel fingerprinting.
- **Fix:** `AndroidMetricsCollector` attempts `/proc/stat` delta sampling
  first, falls back to online-core `cpufreq` scaling (and `/proc/loadavg`)
  when readable on a device kernel, and returns `null` honestly when the
  OS denies access. WebUI, Desktop UI, and Android UI display an explicit
  "Restricted by Android OS" note when `device_class` starts with
  `android_` and `cpu_percent` is absent (#35).
- **Prevention:** Never substitute the app's own process CPU time
  (`Process.getElapsedCpuTime()` or `/proc/self/stat`) for system-wide
  `cpu_percent`, and preserve nullable pointer semantics (`absent != 0`).
