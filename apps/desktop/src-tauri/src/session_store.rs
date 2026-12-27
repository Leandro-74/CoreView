use serde::{Deserialize, Serialize};
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};

const KEYRING_SERVICE: &str = "coreview-desktop";
const KEYRING_USER: &str = "viewer_token";
const META_FILE: &str = "session.json";
const TOKEN_FALLBACK_FILE: &str = "viewer.token";

#[derive(Debug, Clone, Serialize, Deserialize, Default)]
pub struct SavedSessionMeta {
    pub server_url: String,
    pub allow_plaintext_http: bool,
    pub username: String,
    pub expires_at: Option<String>,
    pub user_mode: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SavedSession {
    pub server_url: String,
    pub allow_plaintext_http: bool,
    pub username: String,
    pub expires_at: Option<String>,
    pub user_mode: bool,
    pub has_token: bool,
}

pub fn config_dir() -> Result<PathBuf, String> {
    let base = dirs::config_dir().ok_or_else(|| "unable to locate config directory".to_string())?;
    Ok(base.join("coreview-desktop"))
}

fn ensure_private_dir(dir: &Path) -> Result<(), String> {
    fs::create_dir_all(dir).map_err(|e| format!("create config dir: {e}"))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(dir, fs::Permissions::from_mode(0o700))
            .map_err(|e| format!("set config dir permissions: {e}"))?;
    }
    Ok(())
}

fn write_private_file(path: &Path, data: &[u8]) -> Result<(), String> {
    let parent = path
        .parent()
        .ok_or_else(|| "invalid config file path".to_string())?;
    let name = path
        .file_name()
        .and_then(|s| s.to_str())
        .unwrap_or("file");
    let nanos = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_nanos())
        .unwrap_or(0);
    for attempt in 0..5 {
        let tmp = parent.join(format!(".{name}.tmp.{}.{}.{}", std::process::id(), nanos, attempt));
        let mut opts = OpenOptions::new();
        opts.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            opts.mode(0o600);
        }
        match opts.open(&tmp) {
            Ok(mut f) => {
                if let Err(e) = f.write_all(data).and_then(|_| f.sync_data()) {
                    let _ = fs::remove_file(&tmp);
                    return Err(format!("write temp file: {e}"));
                }
                drop(f);
                if let Err(e) = fs::rename(&tmp, path) {
                    let _ = fs::remove_file(&tmp);
                    return Err(format!("rename config file: {e}"));
                }
                return Ok(());
            }
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists && attempt < 4 => continue,
            Err(e) => return Err(format!("create temp file: {e}")),
        }
    }
    Err("create temp file: failed to allocate unique name".to_string())
}

pub fn save_session(meta: &SavedSessionMeta, token: &str) -> Result<(), String> {
    let dir = config_dir()?;
    save_session_in(&dir, meta, token, true)
}

pub fn save_session_in(
    dir: &Path,
    meta: &SavedSessionMeta,
    token: &str,
    use_keyring: bool,
) -> Result<(), String> {
    ensure_private_dir(dir)?;
    let json = serde_json::to_vec_pretty(meta).map_err(|e| format!("encode session: {e}"))?;
    write_private_file(&dir.join(META_FILE), &json)?;

    let fallback_path = dir.join(TOKEN_FALLBACK_FILE);
    if use_keyring {
        if let Ok(entry) = keyring::Entry::new(KEYRING_SERVICE, KEYRING_USER) {
            if entry.set_password(token).is_ok() {
                let _ = fs::remove_file(&fallback_path);
                return Ok(());
            }
        }
    }
    write_private_file(&fallback_path, token.as_bytes())
}

pub fn save_user_mode(user_mode: bool) -> Result<(), String> {
    let dir = config_dir()?;
    let mut meta = load_meta_in(&dir)?.unwrap_or_default();
    meta.user_mode = user_mode;
    ensure_private_dir(&dir)?;
    let json = serde_json::to_vec_pretty(&meta).map_err(|e| format!("encode session: {e}"))?;
    write_private_file(&dir.join(META_FILE), &json)
}

pub fn load_meta_in(dir: &Path) -> Result<Option<SavedSessionMeta>, String> {
    let path = dir.join(META_FILE);
    match fs::read(&path) {
        Ok(bytes) => {
            let meta = serde_json::from_slice::<SavedSessionMeta>(&bytes)
                .map_err(|e| format!("parse session.json: {e}"))?;
            Ok(Some(meta))
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(e) => Err(format!("read session.json: {e}")),
    }
}

pub fn load_token() -> Result<Option<String>, String> {
    let dir = config_dir()?;
    load_token_in(&dir, true)
}

pub fn load_token_in(dir: &Path, use_keyring: bool) -> Result<Option<String>, String> {
    if use_keyring {
        if let Ok(entry) = keyring::Entry::new(KEYRING_SERVICE, KEYRING_USER) {
            if let Ok(tok) = entry.get_password() {
                if !tok.trim().is_empty() {
                    return Ok(Some(tok));
                }
            }
        }
    }
    let fallback_path = dir.join(TOKEN_FALLBACK_FILE);
    match fs::read_to_string(&fallback_path) {
        Ok(s) => {
            let trimmed = s.trim().to_string();
            if trimmed.is_empty() {
                Ok(None)
            } else {
                Ok(Some(trimmed))
            }
        }
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(None),
        Err(e) => Err(format!("read token file: {e}")),
    }
}

pub fn load_session() -> Result<Option<SavedSession>, String> {
    let dir = config_dir()?;
    load_session_in(&dir, true)
}

pub fn load_session_in(dir: &Path, use_keyring: bool) -> Result<Option<SavedSession>, String> {
    let Some(meta) = load_meta_in(dir)? else {
        return Ok(None);
    };
    let has_token = load_token_in(dir, use_keyring)?.is_some();
    Ok(Some(SavedSession {
        server_url: meta.server_url,
        allow_plaintext_http: meta.allow_plaintext_http,
        username: meta.username,
        expires_at: meta.expires_at,
        user_mode: meta.user_mode,
        has_token,
    }))
}

pub fn clear_session() -> Result<(), String> {
    let dir = config_dir()?;
    clear_session_in(&dir, true)
}

pub fn clear_session_in(dir: &Path, use_keyring: bool) -> Result<(), String> {
    if use_keyring {
        if let Ok(entry) = keyring::Entry::new(KEYRING_SERVICE, KEYRING_USER) {
            let _ = entry.delete_credential();
        }
    }
    let _ = fs::remove_file(dir.join(TOKEN_FALLBACK_FILE));
    let _ = fs::remove_file(dir.join(META_FILE));
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    #[test]
    fn round_trip_and_clear_session_fallback() {
        let dir = tempdir().unwrap();
        assert!(load_session_in(dir.path(), false).unwrap().is_none());

        let meta = SavedSessionMeta {
            server_url: "https://coreview.example.com".to_string(),
            allow_plaintext_http: false,
            username: "operator".to_string(),
            expires_at: Some("2027-01-25T00:00:00Z".to_string()),
            user_mode: true,
        };
        save_session_in(dir.path(), &meta, "viewer-secret-token", false).unwrap();

        let loaded = load_session_in(dir.path(), false).unwrap().unwrap();
        assert_eq!(loaded.server_url, "https://coreview.example.com");
        assert_eq!(loaded.username, "operator");
        assert!(loaded.has_token);
        assert!(loaded.user_mode);

        let token = load_token_in(dir.path(), false).unwrap().unwrap();
        assert_eq!(token, "viewer-secret-token");

        clear_session_in(dir.path(), false).unwrap();
        assert!(load_session_in(dir.path(), false).unwrap().is_none());
        assert!(load_token_in(dir.path(), false).unwrap().is_none());
    }
}
