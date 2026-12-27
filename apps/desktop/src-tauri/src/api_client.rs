use reqwest::{redirect, Client, Method, StatusCode};
use serde::{Deserialize, Serialize};
use serde_json::Value;
use std::net::IpAddr;
use std::time::Duration;
use url::Url;

const USER_AGENT: &str = "CoreView-Desktop/0.2.2";
const TIMEOUT_SECS: u64 = 15;

#[derive(Debug, Clone, Serialize)]
pub struct ApiError {
    pub status: u16,
    pub message: String,
}

impl std::fmt::Display for ApiError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        if self.status > 0 {
            write!(f, "HTTP {}: {}", self.status, self.message)
        } else {
            write!(f, "{}", self.message)
        }
    }
}

impl From<String> for ApiError {
    fn from(message: String) -> Self {
        Self { status: 0, message }
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct LoginViewerResponse {
    pub username: String,
    pub via: String,
    pub scope: String,
    pub token: String,
    pub expires_at: String,
}

pub fn is_loopback_host(host: &str) -> bool {
    let clean = host.trim_start_matches('[').trim_end_matches(']');
    if clean.eq_ignore_ascii_case("localhost") {
        return true;
    }
    clean
        .parse::<IpAddr>()
        .map(|ip| ip.is_loopback())
        .unwrap_or(false)
}

pub fn validate_server_url(raw: &str, allow_plaintext_http: bool) -> Result<Url, String> {
    let trimmed = raw.trim().trim_end_matches('/');
    if trimmed.is_empty() {
        return Err("server URL is required".to_string());
    }
    let url = Url::parse(trimmed).map_err(|e| format!("invalid server URL: {e}"))?;
    if !url.username().is_empty() || url.password().is_some() {
        return Err("server URL must not contain embedded credentials".to_string());
    }
    if url.query().is_some() || url.fragment().is_some() {
        return Err("server URL must not contain a query string or fragment".to_string());
    }
    let host = url
        .host_str()
        .ok_or_else(|| "server URL must include a host".to_string())?;

    match url.scheme() {
        "https" => Ok(url),
        "http" => {
            if allow_plaintext_http || is_loopback_host(host) {
                Ok(url)
            } else {
                Err(format!(
                    "refusing plaintext HTTP to non-loopback host {host:?}; use HTTPS or enable plaintext LAN HTTP explicitly"
                ))
            }
        }
        other => Err(format!("unsupported URL scheme {other:?}; use https:// or http://")),
    }
}

fn build_client() -> Result<Client, ApiError> {
    Client::builder()
        .redirect(redirect::Policy::none())
        .timeout(Duration::from_secs(TIMEOUT_SECS))
        .user_agent(USER_AGENT)
        .build()
        .map_err(|e| ApiError {
            status: 0,
            message: format!("failed to build HTTP client: {e}"),
        })
}

fn build_endpoint(
    base_url: &str,
    allow_plaintext_http: bool,
    segments: &[&str],
    query: &[(&str, &str)],
) -> Result<Url, ApiError> {
    let mut url = validate_server_url(base_url, allow_plaintext_http)?;
    {
        let mut path = url.path_segments_mut().map_err(|_| ApiError {
            status: 0,
            message: "server URL cannot be a base".to_string(),
        })?;
        path.pop_if_empty();
        for seg in segments {
            path.push(seg);
        }
    }
    if !query.is_empty() {
        let mut pairs = url.query_pairs_mut();
        for (k, v) in query {
            if !v.is_empty() {
                pairs.append_pair(k, v);
            }
        }
    }
    Ok(url)
}

async fn send_json(
    method: Method,
    url: Url,
    token: Option<&str>,
    body: Option<Value>,
) -> Result<Value, ApiError> {
    let client = build_client()?;
    let mut req = client.request(method, url);
    if let Some(tok) = token {
        req = req.bearer_auth(tok);
    }
    if let Some(payload) = body {
        req = req.json(&payload);
    }
    let resp = req.send().await.map_err(|e| ApiError {
        status: 0,
        message: format!("network error: {e}"),
    })?;
    let status = resp.status();
    let text = resp.text().await.unwrap_or_default();
    let parsed = if text.trim().is_empty() {
        Value::Null
    } else {
        serde_json::from_str::<Value>(&text).unwrap_or(Value::Null)
    };

    if !status.is_success() {
        let msg = parsed
            .get("error")
            .and_then(|v| v.as_str())
            .filter(|s| !s.is_empty())
            .map(ToString::to_string)
            .unwrap_or_else(|| {
                if status == StatusCode::TOO_MANY_REQUESTS {
                    "rate limited".to_string()
                } else {
                    status
                        .canonical_reason()
                        .unwrap_or("request failed")
                        .to_string()
                }
            });
        return Err(ApiError {
            status: status.as_u16(),
            message: msg,
        });
    }
    Ok(parsed)
}

pub async fn auth_status(base_url: &str, allow_http: bool) -> Result<Value, ApiError> {
    let url = build_endpoint(base_url, allow_http, &["api", "v1", "auth", "status"], &[])?;
    send_json(Method::GET, url, None, None).await
}

pub async fn login_viewer(
    base_url: &str,
    allow_http: bool,
    username: &str,
    password: &str,
) -> Result<LoginViewerResponse, ApiError> {
    let url = build_endpoint(base_url, allow_http, &["api", "v1", "auth", "login"], &[])?;
    let val = send_json(
        Method::POST,
        url,
        None,
        Some(serde_json::json!({
            "username": username,
            "password": password,
            "scope": "viewer"
        })),
    )
    .await?;
    let resp: LoginViewerResponse = serde_json::from_value(val).map_err(|e| ApiError {
        status: 502,
        message: format!("unexpected login response from server: {e}"),
    })?;
    if resp.scope != "viewer" || resp.token.trim().is_empty() {
        return Err(ApiError {
            status: 502,
            message: "server did not issue a viewer-scoped session token (update server to >= v0.1.0+viewer)".to_string(),
        });
    }
    Ok(resp)
}

pub async fn logout_viewer(base_url: &str, allow_http: bool, token: &str) -> Result<(), ApiError> {
    let url = build_endpoint(base_url, allow_http, &["api", "v1", "auth", "logout"], &[])?;
    let _ = send_json(Method::POST, url, Some(token), None).await?;
    Ok(())
}

pub async fn me(base_url: &str, allow_http: bool, token: &str) -> Result<Value, ApiError> {
    let url = build_endpoint(base_url, allow_http, &["api", "v1", "auth", "me"], &[])?;
    send_json(Method::GET, url, Some(token), None).await
}

pub async fn viewer_config(base_url: &str, allow_http: bool, token: &str) -> Result<Value, ApiError> {
    let url = build_endpoint(base_url, allow_http, &["api", "v1", "viewer", "config"], &[])?;
    send_json(Method::GET, url, Some(token), None).await
}

pub async fn list_devices(
    base_url: &str,
    allow_http: bool,
    token: &str,
    state: Option<&str>,
) -> Result<Value, ApiError> {
    let state_val = state.unwrap_or("");
    let url = build_endpoint(
        base_url,
        allow_http,
        &["api", "v1", "devices"],
        &[("state", state_val)],
    )?;
    send_json(Method::GET, url, Some(token), None).await
}

pub fn validate_path_id(id: &str) -> Result<&str, String> {
    if id.is_empty()
        || id != id.trim()
        || id == "."
        || id == ".."
        || id.chars()
            .any(|c| matches!(c, '/' | '\\' | '?' | '#' | '%') || c.is_control())
    {
        return Err("invalid identifier".to_string());
    }
    Ok(id)
}

pub async fn get_device(
    base_url: &str,
    allow_http: bool,
    token: &str,
    id: &str,
) -> Result<Value, ApiError> {
    let id = validate_path_id(id)?;
    let url = build_endpoint(base_url, allow_http, &["api", "v1", "devices", id], &[])?;
    send_json(Method::GET, url, Some(token), None).await
}

pub async fn get_device_widgets(
    base_url: &str,
    allow_http: bool,
    token: &str,
    id: &str,
) -> Result<Value, ApiError> {
    let id = validate_path_id(id)?;
    let url = build_endpoint(
        base_url,
        allow_http,
        &["api", "v1", "devices", id, "widgets"],
        &[],
    )?;
    send_json(Method::GET, url, Some(token), None).await
}

pub async fn get_reports(
    base_url: &str,
    allow_http: bool,
    token: &str,
    id: &str,
    since: Option<&str>,
    order: Option<&str>,
    limit: Option<u32>,
) -> Result<Value, ApiError> {
    let id = validate_path_id(id)?;
    let limit_str = limit.map(|n| n.to_string()).unwrap_or_default();
    let url = build_endpoint(
        base_url,
        allow_http,
        &["api", "v1", "devices", id, "reports"],
        &[
            ("since", since.unwrap_or("")),
            ("order", order.unwrap_or("")),
            ("limit", &limit_str),
        ],
    )?;
    send_json(Method::GET, url, Some(token), None).await
}

pub async fn get_timeline(
    base_url: &str,
    allow_http: bool,
    token: &str,
    id: &str,
    since: Option<&str>,
    order: Option<&str>,
    limit: Option<u32>,
) -> Result<Value, ApiError> {
    let id = validate_path_id(id)?;
    let limit_str = limit.map(|n| n.to_string()).unwrap_or_default();
    let url = build_endpoint(
        base_url,
        allow_http,
        &["api", "v1", "devices", id, "timeline"],
        &[
            ("since", since.unwrap_or("")),
            ("order", order.unwrap_or("")),
            ("limit", &limit_str),
        ],
    )?;
    send_json(Method::GET, url, Some(token), None).await
}

pub async fn list_incidents(
    base_url: &str,
    allow_http: bool,
    token: &str,
    state: Option<&str>,
    device_id: Option<&str>,
    limit: Option<u32>,
) -> Result<Value, ApiError> {
    let limit_str = limit.map(|n| n.to_string()).unwrap_or_default();
    let url = build_endpoint(
        base_url,
        allow_http,
        &["api", "v1", "incidents"],
        &[
            ("state", state.unwrap_or("")),
            ("device_id", device_id.unwrap_or("")),
            ("limit", &limit_str),
        ],
    )?;
    send_json(Method::GET, url, Some(token), None).await
}

#[cfg(test)]
mod tests {
    use super::*;
    use tokio::io::{AsyncReadExt, AsyncWriteExt};
    use tokio::net::TcpListener;

    #[test]
    fn url_validation_rules() {
        assert!(validate_server_url("https://monitor.example.com", false).is_ok());
        assert!(validate_server_url("http://127.0.0.1:8080", false).is_ok());
        assert!(validate_server_url("http://localhost:8080/", false).is_ok());
        assert!(validate_server_url("http://[::1]:8080", false).is_ok());

        assert!(validate_server_url("http://192.168.1.10:8080", false).is_err());
        assert!(validate_server_url("http://192.168.1.10:8080", true).is_ok());
        assert!(validate_server_url("ftp://example.com", true).is_err());
        assert!(validate_server_url("https://user:pass@example.com", false).is_err());
        assert!(validate_server_url("https://example.com?foo=bar", false).is_err());
        assert!(validate_server_url("https://example.com#frag", false).is_err());

        assert!(validate_path_id("dev-123_abc").is_ok());
        assert!(validate_path_id("").is_err());
        assert!(validate_path_id(".").is_err());
        assert!(validate_path_id("..").is_err());
        assert!(validate_path_id("a/b").is_err());
        assert!(validate_path_id("a?x=1").is_err());
        assert!(validate_path_id("dev%2f1").is_err());
    }

    #[tokio::test]
    async fn mock_server_viewer_login_and_bearer_calls() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();
        let base = format!("http://{addr}");

        let server_task = tokio::spawn(async move {
            for _ in 0..3 {
                let (mut sock, _) = listener.accept().await.unwrap();
                let mut buf = vec![0u8; 4096];
                let n = sock.read(&mut buf).await.unwrap();
                let req = String::from_utf8_lossy(&buf[..n]).to_string();

                let resp = if req.starts_with("POST /api/v1/auth/login ") {
                    assert!(req.contains("\"scope\":\"viewer\""));
                    let body = r#"{"username":"op","via":"session","scope":"viewer","token":"tok-123","expires_at":"2027-01-25T00:00:00Z"}"#;
                    format!(
                        "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{}",
                        body.len(),
                        body
                    )
                } else if req.starts_with("GET /api/v1/viewer/config ") {
                    assert!(req.to_ascii_lowercase().contains("authorization: bearer tok-123"));
                    let body = r#"{"report_interval_seconds":5}"#;
                    format!(
                        "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{}",
                        body.len(),
                        body
                    )
                } else {
                    let body = r#"{"error":"admin access required"}"#;
                    format!(
                        "HTTP/1.1 403 Forbidden\r\nContent-Type: application/json\r\nContent-Length: {}\r\n\r\n{}",
                        body.len(),
                        body
                    )
                };
                sock.write_all(resp.as_bytes()).await.unwrap();
            }
        });

        let login = login_viewer(&base, false, "op", "CoreView-Pass1!").await.unwrap();
        assert_eq!(login.token, "tok-123");
        assert_eq!(login.scope, "viewer");

        let cfg = viewer_config(&base, false, &login.token).await.unwrap();
        assert_eq!(cfg["report_interval_seconds"], 5);

        let err = get_device(&base, false, &login.token, "dev-1").await.unwrap_err();
        assert_eq!(err.status, 403);
        assert_eq!(err.message, "admin access required");

        server_task.await.unwrap();
    }
}
