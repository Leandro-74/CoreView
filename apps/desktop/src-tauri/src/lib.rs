mod agent_ctl;
mod api_client;
mod session_store;

use agent_ctl::LocalAgentStatus;
use api_client::{validate_server_url, ApiError, LoginViewerResponse};
use serde_json::Value;
use session_store::{
    clear_session, load_session, load_token, save_session, save_user_mode, SavedSession,
    SavedSessionMeta,
};
use tauri::image::Image;
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, WindowEvent};
use tauri_plugin_opener::OpenerExt;

fn require_active_session() -> Result<(SavedSession, String), ApiError> {
    let session = load_session()
        .map_err(ApiError::from)?
        .ok_or_else(|| ApiError {
            status: 401,
            message: "not signed in".to_string(),
        })?;
    let token = load_token()
        .map_err(ApiError::from)?
        .ok_or_else(|| ApiError {
            status: 401,
            message: "viewer token missing".to_string(),
        })?;
    Ok((session, token))
}

#[tauri::command]
fn get_saved_session() -> Result<Option<SavedSession>, ApiError> {
    load_session().map_err(ApiError::from)
}

#[tauri::command]
async fn login_viewer(
    server_url: String,
    allow_plaintext_http: bool,
    username: String,
    password: String,
    user_mode: bool,
) -> Result<SavedSession, ApiError> {
    let clean_url = validate_server_url(&server_url, allow_plaintext_http)?
        .as_str()
        .trim_end_matches('/')
        .to_string();
    let resp: LoginViewerResponse =
        api_client::login_viewer(&clean_url, allow_plaintext_http, &username, &password).await?;

    let meta = SavedSessionMeta {
        server_url: clean_url,
        allow_plaintext_http,
        username: resp.username.clone(),
        expires_at: Some(resp.expires_at.clone()),
        user_mode,
    };
    save_session(&meta, &resp.token).map_err(ApiError::from)?;

    Ok(SavedSession {
        server_url: meta.server_url,
        allow_plaintext_http: meta.allow_plaintext_http,
        username: meta.username,
        expires_at: meta.expires_at,
        user_mode: meta.user_mode,
        has_token: true,
    })
}

#[tauri::command]
async fn logout_viewer() -> Result<(), ApiError> {
    if let Ok((sess, tok)) = require_active_session() {
        let _ = api_client::logout_viewer(&sess.server_url, sess.allow_plaintext_http, &tok).await;
    }
    clear_session().map_err(ApiError::from)
}

#[tauri::command]
async fn check_viewer_session() -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::me(&sess.server_url, sess.allow_plaintext_http, &tok).await
}

#[tauri::command]
async fn get_viewer_config() -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::viewer_config(&sess.server_url, sess.allow_plaintext_http, &tok).await
}

#[tauri::command]
async fn list_devices(state: Option<String>) -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::list_devices(
        &sess.server_url,
        sess.allow_plaintext_http,
        &tok,
        state.as_deref(),
    )
    .await
}

#[tauri::command]
async fn get_device(id: String) -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::get_device(&sess.server_url, sess.allow_plaintext_http, &tok, &id).await
}

#[tauri::command]
async fn get_device_widgets(id: String) -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::get_device_widgets(&sess.server_url, sess.allow_plaintext_http, &tok, &id).await
}

#[tauri::command]
async fn get_device_reports(
    id: String,
    since: Option<String>,
    order: Option<String>,
    limit: Option<u32>,
) -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::get_reports(
        &sess.server_url,
        sess.allow_plaintext_http,
        &tok,
        &id,
        since.as_deref(),
        order.as_deref(),
        limit,
    )
    .await
}

#[tauri::command]
async fn get_device_timeline(
    id: String,
    since: Option<String>,
    order: Option<String>,
    limit: Option<u32>,
) -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::get_timeline(
        &sess.server_url,
        sess.allow_plaintext_http,
        &tok,
        &id,
        since.as_deref(),
        order.as_deref(),
        limit,
    )
    .await
}

#[tauri::command]
async fn list_incidents(
    state: Option<String>,
    device_id: Option<String>,
    limit: Option<u32>,
) -> Result<Value, ApiError> {
    let (sess, tok) = require_active_session()?;
    api_client::list_incidents(
        &sess.server_url,
        sess.allow_plaintext_http,
        &tok,
        state.as_deref(),
        device_id.as_deref(),
        limit,
    )
    .await
}

#[tauri::command]
async fn check_server_auth_status(
    server_url: String,
    allow_plaintext_http: bool,
) -> Result<Value, ApiError> {
    api_client::auth_status(&server_url, allow_plaintext_http).await
}

#[tauri::command]
async fn get_local_agent_status(user_mode: bool) -> Result<LocalAgentStatus, String> {
    tokio::task::spawn_blocking(move || agent_ctl::get_local_agent_status(user_mode))
        .await
        .map_err(|e| format!("status task failed: {e}"))
}

#[tauri::command]
async fn enroll_local_agent(
    server_url: String,
    code: String,
    device_name: Option<String>,
    user_mode: bool,
    allow_plaintext_http: bool,
) -> Result<LocalAgentStatus, String> {
    let _ = save_user_mode(user_mode);
    tokio::task::spawn_blocking(move || {
        agent_ctl::enroll_local_agent(
            &server_url,
            &code,
            device_name.as_deref(),
            user_mode,
            allow_plaintext_http,
        )
    })
    .await
    .map_err(|e| format!("enroll task failed: {e}"))?
}

#[tauri::command]
async fn install_local_service(user_mode: bool) -> Result<LocalAgentStatus, String> {
    let _ = save_user_mode(user_mode);
    tokio::task::spawn_blocking(move || agent_ctl::install_local_service(user_mode))
        .await
        .map_err(|e| format!("install task failed: {e}"))?
}

#[tauri::command]
async fn uninstall_local_service(user_mode: bool) -> Result<LocalAgentStatus, String> {
    let _ = save_user_mode(user_mode);
    tokio::task::spawn_blocking(move || agent_ctl::uninstall_local_service(user_mode))
        .await
        .map_err(|e| format!("uninstall task failed: {e}"))?
}

#[tauri::command]
fn open_web_admin(app: AppHandle) -> Result<(), String> {
    let sess = load_session()?.ok_or_else(|| "sign in first to open web admin".to_string())?;
    let url = validate_server_url(&sess.server_url, sess.allow_plaintext_http)?;
    app.opener()
        .open_url(url.as_str(), None::<&str>)
        .map_err(|e| format!("failed to open browser: {e}"))
}

fn show_main_window(app: &AppHandle) {
    if let Some(win) = app.get_webview_window("main") {
        let _ = win.show();
        let _ = win.unminimize();
        let _ = win.set_focus();
    }
}

fn setup_tray(app: &AppHandle) -> Result<(), Box<dyn std::error::Error>> {
    let open_item = MenuItem::with_id(app, "open_dashboard", "Open Dashboard", true, None::<&str>)?;
    let web_item = MenuItem::with_id(app, "open_web_admin", "Open Web Admin", true, None::<&str>)?;
    let sep = PredefinedMenuItem::separator(app)?;
    let quit_item = MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?;
    let menu = Menu::with_items(app, &[&open_item, &web_item, &sep, &quit_item])?;

    let icon = Image::from_bytes(include_bytes!("../icons/tray.png"))?;
    TrayIconBuilder::with_id("coreview-tray")
        .icon(icon)
        .tooltip("CoreView")
        .menu(&menu)
        .show_menu_on_left_click(false)
        .on_menu_event(|app, event| match event.id().as_ref() {
            "open_dashboard" => show_main_window(app),
            "open_web_admin" => {
                let _ = open_web_admin(app.clone());
            }
            "quit" => app.exit(0),
            _ => {}
        })
        .on_tray_icon_event(|tray, event| {
            if let TrayIconEvent::Click {
                button: MouseButton::Left,
                button_state: MouseButtonState::Up,
                ..
            } = event
            {
                show_main_window(tray.app_handle());
            }
        })
        .build(app)?;
    Ok(())
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_opener::init())
        .setup(|app| {
            setup_tray(app.handle())?;
            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .invoke_handler(tauri::generate_handler![
            get_saved_session,
            login_viewer,
            logout_viewer,
            check_viewer_session,
            get_viewer_config,
            list_devices,
            get_device,
            get_device_widgets,
            get_device_reports,
            get_device_timeline,
            list_incidents,
            check_server_auth_status,
            get_local_agent_status,
            enroll_local_agent,
            install_local_service,
            uninstall_local_service,
            open_web_admin
        ])
        .run(tauri::generate_context!())
        .expect("error while running CoreView desktop application");
}
