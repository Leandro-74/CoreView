use crate::api_client::validate_server_url;
use serde::{Deserialize, Serialize};
use std::fs;
use std::path::{Path, PathBuf};
use std::process::Command;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DeviceJson {
    pub device_id: String,
    pub fingerprint: String,
    pub server_url: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct LocalAgentStatus {
    pub platform: String,
    pub binary_path: Option<String>,
    pub user_mode: bool,
    pub data_dir: String,
    pub enrolled: bool,
    pub device_id: Option<String>,
    pub fingerprint: Option<String>,
    pub server_url: Option<String>,
    pub service_status: String,
}

struct TempSecretFile {
    path: PathBuf,
}

impl TempSecretFile {
    fn create(content: &str) -> Result<Self, String> {
        let dir = dirs::runtime_dir()
            .or_else(dirs::cache_dir)
            .unwrap_or_else(std::env::temp_dir);
        fs::create_dir_all(&dir).map_err(|e| format!("create temp dir: {e}"))?;
        let uniq = format!(
            "coreview-enroll-{}-{}.tmp",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .map(|d| d.as_nanos())
                .unwrap_or(0)
        );
        let path = dir.join(uniq);
        fs::write(&path, content.as_bytes()).map_err(|e| format!("write temp secret: {e}"))?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&path, fs::Permissions::from_mode(0o600))
                .map_err(|e| format!("chmod temp secret: {e}"))?;
        }
        Ok(Self { path })
    }
}

impl Drop for TempSecretFile {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.path);
    }
}

pub fn current_platform() -> &'static str {
    if cfg!(target_os = "windows") {
        "windows"
    } else {
        "linux"
    }
}

pub fn effective_user_mode(requested: bool) -> bool {
    if cfg!(target_os = "windows") {
        false
    } else {
        requested
    }
}

pub fn default_data_dir(user_mode: bool) -> PathBuf {
    #[cfg(target_os = "windows")]
    {
        let _ = user_mode;
        let prog_data = std::env::var_os("ProgramData")
            .map(PathBuf::from)
            .unwrap_or_else(|| PathBuf::from(r"C:\ProgramData"));
        prog_data.join("CoreView").join("Agent")
    }
    #[cfg(not(target_os = "windows"))]
    {
        if user_mode {
            if let Some(env_dir) = std::env::var_os("COREVIEW_AGENT_DATA_DIR") {
                if !env_dir.is_empty() {
                    return PathBuf::from(env_dir);
                }
            }
            if let Some(cfg) = dirs::config_dir() {
                return cfg.join("coreview-agent");
            }
        }
        PathBuf::from("/var/lib/coreview-agent")
    }
}

pub fn find_agent_binary() -> Option<PathBuf> {
    if let Some(p) = std::env::var_os("COREVIEW_AGENT_BIN") {
        let pb = PathBuf::from(p);
        if pb.is_file() {
            return Some(pb);
        }
    }
    let exe_name = if cfg!(target_os = "windows") {
        "coreview-agent.exe"
    } else {
        "coreview-agent"
    };
    if let Ok(cur) = std::env::current_exe() {
        if let Some(parent) = cur.parent() {
            let sibling = parent.join(exe_name);
            if sibling.is_file() {
                return Some(sibling);
            }
        }
    }
    if let Some(path_var) = std::env::var_os("PATH") {
        for dir in std::env::split_paths(&path_var) {
            let candidate = dir.join(exe_name);
            if candidate.is_file() {
                return Some(candidate);
            }
        }
    }
    #[cfg(target_os = "windows")]
    let fallbacks = [
        PathBuf::from(r"C:\Program Files\CoreView\coreview-agent.exe"),
        PathBuf::from(r"C:\ProgramData\CoreView\bin\coreview-agent.exe"),
    ];
    #[cfg(not(target_os = "windows"))]
    let fallbacks = [
        PathBuf::from("/usr/local/bin/coreview-agent"),
        PathBuf::from("/usr/bin/coreview-agent"),
    ];
    for f in fallbacks {
        if f.is_file() {
            return Some(f);
        }
    }
    None
}

pub fn read_device_info(data_dir: &Path) -> Option<DeviceJson> {
    let raw = fs::read(data_dir.join("device.json")).ok()?;
    serde_json::from_slice::<DeviceJson>(&raw).ok()
}

pub fn build_enroll_args(
    server_url: &str,
    data_dir: &Path,
    device_name: Option<&str>,
    code_file: Option<&Path>,
) -> Vec<String> {
    let mut args = vec![
        "enroll".to_string(),
        "-server".to_string(),
        server_url.trim().trim_end_matches('/').to_string(),
        "-data-dir".to_string(),
        data_dir.to_string_lossy().to_string(),
    ];
    if let Some(name) = device_name.map(str::trim).filter(|s| !s.is_empty()) {
        args.push("-name".to_string());
        args.push(name.to_string());
    }
    if let Some(cf) = code_file {
        args.push("-code-file".to_string());
        args.push(cf.to_string_lossy().to_string());
    }
    args
}

pub fn build_service_args(action: &str, user_mode: bool, data_dir: Option<&Path>) -> Vec<String> {
    let mut args = vec!["service".to_string(), action.to_string()];
    if user_mode && !cfg!(target_os = "windows") {
        args.push("-user".to_string());
    }
    if action == "install" {
        if let Some(dir) = data_dir {
            args.push("-data-dir".to_string());
            args.push(dir.to_string_lossy().to_string());
        }
    }
    args
}

fn configure_no_window(cmd: &mut Command) {
    #[cfg(target_os = "windows")]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }
    #[cfg(not(target_os = "windows"))]
    let _ = cmd;
}

fn run_capture(mut cmd: Command) -> Result<String, String> {
    configure_no_window(&mut cmd);
    let out = cmd.output().map_err(|e| format!("spawn command failed: {e}"))?;
    let stdout = String::from_utf8_lossy(&out.stdout).trim().to_string();
    let stderr = String::from_utf8_lossy(&out.stderr).trim().to_string();
    if !out.status.success() {
        let detail = if !stderr.is_empty() { stderr } else { stdout };
        return Err(if detail.is_empty() {
            format!("command exited with {}", out.status)
        } else {
            detail
        });
    }
    Ok(if !stdout.is_empty() { stdout } else { stderr })
}

#[cfg(target_os = "windows")]
fn ps_single_quote(s: &str) -> String {
    format!("'{}'", s.replace('\'', "''"))
}

#[cfg(target_os = "windows")]
fn run_elevated_windows(bin: &Path, args: &[String]) -> Result<(), String> {
    let arg_list = args
        .iter()
        .map(|a| ps_single_quote(a))
        .collect::<Vec<_>>()
        .join(",");
    let script = format!(
        "$p = Start-Process -FilePath {} -ArgumentList @({}) -Verb RunAs -Wait -PassThru; exit $p.ExitCode",
        ps_single_quote(&bin.to_string_lossy()),
        arg_list
    );
    let mut cmd = Command::new("powershell.exe");
    cmd.args(["-NoProfile", "-NonInteractive", "-Command", &script]);
    let _ = run_capture(cmd)?;
    Ok(())
}

#[cfg(not(target_os = "windows"))]
fn run_elevated_linux(bin: &Path, args: &[String], allow_plaintext_http: bool) -> Result<(), String> {
    let mut cmd = Command::new("pkexec");
    if allow_plaintext_http {
        cmd.arg("env")
            .arg("COREVIEW_ALLOW_PLAINTEXT_HTTP=1")
            .arg(bin)
            .args(args);
    } else {
        cmd.arg(bin).args(args);
    }
    let _ = run_capture(cmd)?;
    Ok(())
}

pub fn get_local_agent_status(requested_user_mode: bool) -> LocalAgentStatus {
    let user_mode = effective_user_mode(requested_user_mode);
    let data_dir = default_data_dir(user_mode);
    let dev = read_device_info(&data_dir);
    let bin = find_agent_binary();

    let service_status = match &bin {
        None => "agent binary not found".to_string(),
        Some(bin_path) => {
            let mut cmd = Command::new(bin_path);
            cmd.args(build_service_args("status", user_mode, None));
            match run_capture(cmd) {
                Ok(out) => out
                    .strip_prefix("coreview-agent service:")
                    .map(str::trim)
                    .unwrap_or(&out)
                    .to_string(),
                Err(err) => format!("error: {err}"),
            }
        }
    };

    LocalAgentStatus {
        platform: current_platform().to_string(),
        binary_path: bin.map(|p| p.to_string_lossy().to_string()),
        user_mode,
        data_dir: data_dir.to_string_lossy().to_string(),
        enrolled: dev.is_some(),
        device_id: dev.as_ref().map(|d| d.device_id.clone()),
        fingerprint: dev.as_ref().map(|d| d.fingerprint.clone()),
        server_url: dev.map(|d| d.server_url),
        service_status,
    }
}

pub fn enroll_local_agent(
    server_url: &str,
    code: &str,
    device_name: Option<&str>,
    requested_user_mode: bool,
    allow_plaintext_http: bool,
) -> Result<LocalAgentStatus, String> {
    let url = validate_server_url(server_url, allow_plaintext_http)?;
    let trimmed_code = code.trim();
    if trimmed_code.is_empty() {
        return Err("enrollment code is required".to_string());
    }
    let bin = find_agent_binary().ok_or_else(|| {
        "coreview-agent binary not found; install it or set COREVIEW_AGENT_BIN".to_string()
    })?;
    let user_mode = effective_user_mode(requested_user_mode);
    let data_dir = default_data_dir(user_mode);

    #[cfg(target_os = "windows")]
    {
        let secret_file = TempSecretFile::create(trimmed_code)?;
        let args = build_enroll_args(url.as_str(), &data_dir, device_name, Some(&secret_file.path));
        if allow_plaintext_http {
            // Pass env inside elevated PowerShell wrapper via Start-Process? Start-Process doesn't forward env on RunAs,
            // so run powershell wrapper when plaintext opt-in is active.
            let inner = args
                .iter()
                .map(|a| ps_single_quote(a))
                .collect::<Vec<_>>()
                .join(" ");
            let ps_inner = format!(
                "$env:COREVIEW_ALLOW_PLAINTEXT_HTTP='1'; & {} {}; exit $LASTEXITCODE",
                ps_single_quote(&bin.to_string_lossy()),
                inner
            );
            run_elevated_windows(
                Path::new("powershell.exe"),
                &[
                    "-NoProfile".to_string(),
                    "-NonInteractive".to_string(),
                    "-Command".to_string(),
                    ps_inner,
                ],
            )?;
        } else {
            run_elevated_windows(&bin, &args)?;
        }
    }

    #[cfg(not(target_os = "windows"))]
    {
        if user_mode {
            let args = build_enroll_args(url.as_str(), &data_dir, device_name, None);
            let mut cmd = Command::new(&bin);
            cmd.args(&args);
            cmd.env("COREVIEW_ENROLL_CODE", trimmed_code);
            if allow_plaintext_http {
                cmd.env("COREVIEW_ALLOW_PLAINTEXT_HTTP", "1");
            }
            let _ = run_capture(cmd)?;
        } else {
            let secret_file = TempSecretFile::create(trimmed_code)?;
            let args = build_enroll_args(url.as_str(), &data_dir, device_name, Some(&secret_file.path));
            run_elevated_linux(&bin, &args, allow_plaintext_http)?;
        }
    }

    Ok(get_local_agent_status(user_mode))
}

pub fn install_local_service(requested_user_mode: bool) -> Result<LocalAgentStatus, String> {
    let bin = find_agent_binary().ok_or_else(|| {
        "coreview-agent binary not found; install it or set COREVIEW_AGENT_BIN".to_string()
    })?;
    let user_mode = effective_user_mode(requested_user_mode);
    let data_dir = default_data_dir(user_mode);
    let args = build_service_args("install", user_mode, Some(&data_dir));

    #[cfg(target_os = "windows")]
    run_elevated_windows(&bin, &args)?;

    #[cfg(not(target_os = "windows"))]
    {
        if user_mode {
            let mut cmd = Command::new(&bin);
            cmd.args(&args);
            let _ = run_capture(cmd)?;
        } else {
            run_elevated_linux(&bin, &args, false)?;
        }
    }

    Ok(get_local_agent_status(user_mode))
}

pub fn uninstall_local_service(requested_user_mode: bool) -> Result<LocalAgentStatus, String> {
    let bin = find_agent_binary().ok_or_else(|| {
        "coreview-agent binary not found; install it or set COREVIEW_AGENT_BIN".to_string()
    })?;
    let user_mode = effective_user_mode(requested_user_mode);
    let args = build_service_args("uninstall", user_mode, None);

    #[cfg(target_os = "windows")]
    run_elevated_windows(&bin, &args)?;

    #[cfg(not(target_os = "windows"))]
    {
        if user_mode {
            let mut cmd = Command::new(&bin);
            cmd.args(&args);
            let _ = run_capture(cmd)?;
        } else {
            run_elevated_linux(&bin, &args, false)?;
        }
    }

    Ok(get_local_agent_status(user_mode))
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[test]
    fn enroll_args_never_pass_secret_flag() {
        let dir = PathBuf::from("/var/lib/coreview-agent");
        let cf = PathBuf::from("/tmp/secret.txt");
        let args = build_enroll_args("https://cv.example/", &dir, Some("laptop"), Some(&cf));
        assert!(!args.iter().any(|a| a == "-code"));
        assert!(args.windows(2).any(|w| w == ["-code-file", "/tmp/secret.txt"]));
        assert!(args.windows(2).any(|w| w == ["-server", "https://cv.example"]));
        assert!(args.windows(2).any(|w| w == ["-name", "laptop"]));
    }

    #[test]
    fn read_device_json_ignores_missing_and_parses_valid() {
        let dir = tempdir().unwrap();
        assert!(read_device_info(dir.path()).is_none());

        fs::write(
            dir.path().join("device.json"),
            r#"{"device_id":"d1","fingerprint":"fp1","server_url":"https://cv.example"}"#,
        )
        .unwrap();
        let dev = read_device_info(dir.path()).unwrap();
        assert_eq!(dev.device_id, "d1");
        assert_eq!(dev.fingerprint, "fp1");
        assert_eq!(dev.server_url, "https://cv.example");
    }
}
