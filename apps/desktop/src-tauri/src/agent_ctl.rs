use crate::api_client::validate_server_url;
use serde::{Deserialize, Serialize};
use std::collections::hash_map::RandomState;
use std::fs::{self, OpenOptions};
use std::hash::{BuildHasher, Hasher};
use std::io::Write;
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

fn random_u64_pair() -> (u64, u64) {
    #[cfg(unix)]
    if let Ok(mut f) = fs::File::open("/dev/urandom") {
        use std::io::Read;
        let mut buf = [0u8; 16];
        if f.read_exact(&mut buf).is_ok() {
            let a = u64::from_le_bytes(buf[0..8].try_into().unwrap());
            let b = u64::from_le_bytes(buf[8..16].try_into().unwrap());
            return (a, b);
        }
    }
    let nanos = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_nanos() as u64)
        .unwrap_or(0);
    let mut h1 = RandomState::new().build_hasher();
    h1.write_u64(nanos ^ u64::from(std::process::id()));
    let mut h2 = RandomState::new().build_hasher();
    h2.write_u64(nanos.rotate_left(17));
    (h1.finish(), h2.finish())
}

impl TempSecretFile {
    fn create(content: &str) -> Result<Self, String> {
        let base = dirs::runtime_dir()
            .or_else(dirs::cache_dir)
            .unwrap_or_else(std::env::temp_dir);
        let dir = base.join("coreview-desktop-tmp");
        fs::create_dir_all(&dir).map_err(|e| format!("create temp dir: {e}"))?;
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            fs::set_permissions(&dir, fs::Permissions::from_mode(0o700))
                .map_err(|e| format!("chmod temp dir: {e}"))?;
        }
        for attempt in 0..5 {
            let (r1, r2) = random_u64_pair();
            let uniq = format!(
                "coreview-enroll-{}-{:016x}{:016x}.tmp",
                std::process::id(),
                r1,
                r2
            );
            let path = dir.join(uniq);
            let mut opts = OpenOptions::new();
            opts.write(true).create_new(true);
            #[cfg(unix)]
            {
                use std::os::unix::fs::OpenOptionsExt;
                opts.mode(0o600);
            }
            match opts.open(&path) {
                Ok(mut f) => {
                    if let Err(e) = f.write_all(content.as_bytes()).and_then(|_| f.sync_data()) {
                        let _ = fs::remove_file(&path);
                        return Err(format!("write temp secret: {e}"));
                    }
                    return Ok(Self { path });
                }
                Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists && attempt < 4 => continue,
                Err(e) => return Err(format!("create temp secret: {e}")),
            }
        }
        Err("create temp secret: failed to allocate unique file".to_string())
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

#[cfg(not(target_os = "windows"))]
fn is_trusted_root_file(path: &Path) -> bool {
    use std::os::unix::fs::MetadataExt;
    let Ok(meta) = fs::symlink_metadata(path) else {
        return false;
    };
    !meta.file_type().is_symlink()
        && meta.is_file()
        && meta.uid() == 0
        && (meta.mode() & 0o022) == 0
}

pub fn find_trusted_elevated_agent_binary() -> Option<PathBuf> {
    #[cfg(not(target_os = "windows"))]
    {
        for p in [
            PathBuf::from("/usr/local/bin/coreview-agent"),
            PathBuf::from("/usr/bin/coreview-agent"),
        ] {
            if is_trusted_root_file(&p) {
                return Some(p);
            }
        }
        None
    }
    #[cfg(target_os = "windows")]
    {
        let prog_files = std::env::var_os("ProgramFiles")
            .map(PathBuf::from)
            .unwrap_or_else(|| PathBuf::from(r"C:\Program Files"));
        let default_bin = prog_files.join("CoreView").join("coreview-agent.exe");
        if default_bin.is_file() {
            return Some(default_bin);
        }
        if let Ok(cur) = std::env::current_exe() {
            if let Some(parent) = cur.parent() {
                let sibling = parent.join("coreview-agent.exe");
                if sibling.is_file() {
                    if let (Ok(canon_sib), Ok(canon_pf)) =
                        (fs::canonicalize(&sibling), fs::canonicalize(&prog_files))
                    {
                        if canon_sib.starts_with(&canon_pf) {
                            return Some(canon_sib);
                        }
                    }
                }
            }
        }
        None
    }
}

pub fn validate_device_name(name: Option<&str>) -> Result<Option<String>, String> {
    let Some(raw) = name else {
        return Ok(None);
    };
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Ok(None);
    }
    if trimmed.len() > 128 {
        return Err("device name must be at most 128 bytes".to_string());
    }
    for c in trimmed.chars() {
        if c.is_control()
            || matches!(
                c,
                '\'' | '"' | '`' | '\u{2018}' | '\u{2019}' | '\u{201A}' | '\u{201B}' | '\u{201C}' | '\u{201D}'
            )
        {
            return Err("device name contains unsupported characters".to_string());
        }
    }
    Ok(Some(trimmed.to_string()))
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

#[allow(dead_code)]
fn ps_single_quote(s: &str) -> String {
    format!("'{}'", s.replace('\'', "''"))
}

#[allow(dead_code)]
fn win_argv_quote(arg: &str) -> String {
    if !arg.is_empty()
        && !arg
            .chars()
            .any(|c| matches!(c, ' ' | '\t' | '\n' | '\r' | '"'))
    {
        return arg.to_string();
    }
    let mut out = String::with_capacity(arg.len() + 2);
    out.push('"');
    let mut backslashes = 0usize;
    for ch in arg.chars() {
        match ch {
            '\\' => backslashes += 1,
            '"' => {
                for _ in 0..(backslashes * 2 + 1) {
                    out.push('\\');
                }
                out.push('"');
                backslashes = 0;
            }
            _ => {
                for _ in 0..backslashes {
                    out.push('\\');
                }
                backslashes = 0;
                out.push(ch);
            }
        }
    }
    for _ in 0..(backslashes * 2) {
        out.push('\\');
    }
    out.push('"');
    out
}

#[allow(dead_code)]
fn encode_ps_utf16le_base64(script: &str) -> String {
    const TABLE: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let bytes: Vec<u8> = script.encode_utf16().flat_map(|u| u.to_le_bytes()).collect();
    let mut out = String::with_capacity(bytes.len().div_ceil(3) * 4);
    for chunk in bytes.chunks(3) {
        let b0 = chunk[0];
        let b1 = if chunk.len() > 1 { chunk[1] } else { 0 };
        let b2 = if chunk.len() > 2 { chunk[2] } else { 0 };
        out.push(TABLE[(b0 >> 2) as usize] as char);
        out.push(TABLE[(((b0 & 0x03) << 4) | (b1 >> 4)) as usize] as char);
        out.push(if chunk.len() > 1 {
            TABLE[(((b1 & 0x0F) << 2) | (b2 >> 6)) as usize] as char
        } else {
            '='
        });
        out.push(if chunk.len() > 2 {
            TABLE[(b2 & 0x3F) as usize] as char
        } else {
            '='
        });
    }
    out
}

#[cfg(target_os = "windows")]
fn system_powershell_exe() -> PathBuf {
    let root = std::env::var_os("SystemRoot")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from(r"C:\Windows"));
    root.join("System32")
        .join("WindowsPowerShell")
        .join("v1.0")
        .join("powershell.exe")
}

#[cfg(target_os = "windows")]
fn run_elevated_windows(bin: &Path, args: &[String]) -> Result<(), String> {
    let joined_args = args
        .iter()
        .map(|a| win_argv_quote(a))
        .collect::<Vec<_>>()
        .join(" ");
    let script = if args.is_empty() {
        format!(
            "$p = Start-Process -FilePath {} -Verb RunAs -Wait -PassThru; exit $p.ExitCode",
            ps_single_quote(&bin.to_string_lossy()),
        )
    } else {
        format!(
            "$p = Start-Process -FilePath {} -ArgumentList {} -Verb RunAs -Wait -PassThru; exit $p.ExitCode",
            ps_single_quote(&bin.to_string_lossy()),
            ps_single_quote(&joined_args)
        )
    };
    let encoded = encode_ps_utf16le_base64(&script);
    let mut cmd = Command::new(system_powershell_exe());
    cmd.args(["-NoProfile", "-NonInteractive", "-EncodedCommand", &encoded]);
    let _ = run_capture(cmd)?;
    Ok(())
}

#[cfg(not(target_os = "windows"))]
fn run_elevated_linux(bin: &Path, args: &[String], allow_plaintext_http: bool) -> Result<(), String> {
    let mut cmd = Command::new("pkexec");
    cmd.arg("--");
    if allow_plaintext_http {
        cmd.arg("/usr/bin/env")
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
    let validated_name = validate_device_name(device_name)?;
    let trimmed_code = code.trim();
    if trimmed_code.is_empty() {
        return Err("enrollment code is required".to_string());
    }
    let user_mode = effective_user_mode(requested_user_mode);
    let bin = if cfg!(target_os = "windows") || !user_mode {
        find_trusted_elevated_agent_binary().ok_or_else(|| {
            "coreview-agent binary not found in a trusted system directory".to_string()
        })?
    } else {
        find_agent_binary().ok_or_else(|| {
            "coreview-agent binary not found; install it or set COREVIEW_AGENT_BIN".to_string()
        })?
    };
    let data_dir = default_data_dir(user_mode);

    #[cfg(target_os = "windows")]
    {
        let secret_file = TempSecretFile::create(trimmed_code)?;
        let args = build_enroll_args(
            url.as_str(),
            &data_dir,
            validated_name.as_deref(),
            Some(&secret_file.path),
        );
        if allow_plaintext_http {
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
            let encoded_inner = encode_ps_utf16le_base64(&ps_inner);
            run_elevated_windows(
                &system_powershell_exe(),
                &[
                    "-NoProfile".to_string(),
                    "-NonInteractive".to_string(),
                    "-EncodedCommand".to_string(),
                    encoded_inner,
                ],
            )?;
        } else {
            run_elevated_windows(&bin, &args)?;
        }
    }

    #[cfg(not(target_os = "windows"))]
    {
        if user_mode {
            let args = build_enroll_args(url.as_str(), &data_dir, validated_name.as_deref(), None);
            let mut cmd = Command::new(&bin);
            cmd.args(&args);
            cmd.env("COREVIEW_ENROLL_CODE", trimmed_code);
            if allow_plaintext_http {
                cmd.env("COREVIEW_ALLOW_PLAINTEXT_HTTP", "1");
            }
            let _ = run_capture(cmd)?;
        } else {
            let secret_file = TempSecretFile::create(trimmed_code)?;
            let args = build_enroll_args(
                url.as_str(),
                &data_dir,
                validated_name.as_deref(),
                Some(&secret_file.path),
            );
            run_elevated_linux(&bin, &args, allow_plaintext_http)?;
        }
    }

    Ok(get_local_agent_status(user_mode))
}

pub fn install_local_service(requested_user_mode: bool) -> Result<LocalAgentStatus, String> {
    let user_mode = effective_user_mode(requested_user_mode);
    let bin = if cfg!(target_os = "windows") || !user_mode {
        find_trusted_elevated_agent_binary().ok_or_else(|| {
            "coreview-agent binary not found in a trusted system directory".to_string()
        })?
    } else {
        find_agent_binary().ok_or_else(|| {
            "coreview-agent binary not found; install it or set COREVIEW_AGENT_BIN".to_string()
        })?
    };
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
    let user_mode = effective_user_mode(requested_user_mode);
    let bin = if cfg!(target_os = "windows") || !user_mode {
        find_trusted_elevated_agent_binary().ok_or_else(|| {
            "coreview-agent binary not found in a trusted system directory".to_string()
        })?
    } else {
        find_agent_binary().ok_or_else(|| {
            "coreview-agent binary not found; install it or set COREVIEW_AGENT_BIN".to_string()
        })?
    };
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

    #[test]
    fn validates_device_name_and_quoting() {
        assert_eq!(validate_device_name(None).unwrap(), None);
        assert_eq!(validate_device_name(Some("  ")).unwrap(), None);
        assert_eq!(
            validate_device_name(Some(" my-host_01 ")).unwrap().as_deref(),
            Some("my-host_01")
        );
        assert!(validate_device_name(Some("bad'name")).is_err());
        assert!(validate_device_name(Some("bad\"name")).is_err());
        assert!(validate_device_name(Some("bad`id")).is_err());
        assert!(validate_device_name(Some("bad\u{2019}quote")).is_err());
        assert!(validate_device_name(Some("bad\nline")).is_err());
        assert!(validate_device_name(Some(&"a".repeat(129))).is_err());

        assert_eq!(win_argv_quote("simple"), "simple");
        assert_eq!(win_argv_quote("a b"), "\"a b\"");
        assert_eq!(win_argv_quote(r#"C:\dir\"#), r#"C:\dir\"#);
        assert_eq!(win_argv_quote(r#"C:\Program Files\"#), r#""C:\Program Files\\""#);
        assert_eq!(win_argv_quote(r#"a\"b"#), r#""a\\\"b""#);

        // "hi" in UTF-16LE base64: 68 00 69 00 -> aABpAA==
        assert_eq!(encode_ps_utf16le_base64("hi"), "aABpAA==");
        assert_eq!(encode_ps_utf16le_base64("a"), "YQA=");
    }
}
