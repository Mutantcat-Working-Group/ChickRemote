mod config;
mod process;

use config::Settings;
use process::Engine;
use serde::Serialize;
use std::{
    fs::{self, OpenOptions},
    io::{Read, Seek, SeekFrom, Write},
    path::{Path, PathBuf},
    process::{Command, Stdio},
    sync::Mutex,
    time::{Duration, Instant},
};
use tauri::{Manager, State};

#[derive(Default)]
struct Runtime {
    engine: Engine,
    port: Option<u16>,
    dashboard_token: Option<String>,
}
type Shared = Mutex<Runtime>;

fn data_dir(app: &tauri::AppHandle) -> Result<PathBuf, String> {
    let dir = app.path().app_data_dir().map_err(|e| e.to_string())?;
    fs::create_dir_all(&dir).map_err(|e| e.to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        fs::set_permissions(&dir, fs::Permissions::from_mode(0o700)).map_err(|e| e.to_string())?;
    }
    Ok(dir)
}

fn private_write(path: &Path, data: &[u8]) -> Result<(), String> {
    let mut options = OpenOptions::new();
    options.write(true).create(true);
    #[cfg(unix)]
    {
        use std::os::unix::fs::OpenOptionsExt;
        options.mode(0o600);
    }
    let mut file = options.open(path).map_err(|e| e.to_string())?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        // OpenOptions::mode only applies when creating a file. Normalize an
        // existing file before truncating or writing any new secret bytes.
        file.set_permissions(fs::Permissions::from_mode(0o600))
            .map_err(|e| e.to_string())?;
    }
    file.set_len(0).map_err(|e| e.to_string())?;
    file.write_all(data).map_err(|e| e.to_string())?;
    file.sync_all().map_err(|e| e.to_string())
}

#[tauri::command]
fn load_settings(app: tauri::AppHandle) -> Result<Settings, String> {
    let path = data_dir(&app)?.join("settings.json");
    match fs::read(path) {
        Ok(data) => serde_json::from_slice(&data).map_err(|e| e.to_string()),
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => Ok(Settings::default()),
        Err(e) => Err(e.to_string()),
    }
}

#[tauri::command]
fn save_settings(
    app: tauri::AppHandle,
    state: State<Shared>,
    mut settings: Settings,
) -> Result<(), String> {
    let mut runtime = state.lock().map_err(|e| e.to_string())?;
    if runtime.engine.running()? {
        return Err("Stop the client before changing settings".into());
    }
    settings.ensure_dashboard_token()?;
    settings.validate()?;
    private_write(
        &data_dir(&app)?.join("settings.json"),
        &serde_json::to_vec_pretty(&settings).map_err(|e| e.to_string())?,
    )
}

#[tauri::command]
fn start_client(app: tauri::AppHandle, state: State<Shared>) -> Result<(), String> {
    let mut runtime = state.lock().map_err(|e| e.to_string())?;
    if runtime.engine.running()? {
        return Err("Client is already running".into());
    }
    let mut settings = load_settings(app.clone())?;
    settings.ensure_dashboard_token()?;
    settings.validate()?;
    let dir = data_dir(&app)?;
    private_write(
        &dir.join("settings.json"),
        &serde_json::to_vec_pretty(&settings).map_err(|e| e.to_string())?,
    )?;
    let listener = std::net::TcpListener::bind(("127.0.0.1", settings.dashboard_port))
        .map_err(|e| format!("Dashboard port unavailable: {e}"))?;
    let config_path = dir.join("client.yaml");
    // JSON is valid YAML, and structured serialization prevents YAML injection.
    private_write(
        &config_path,
        &serde_json::to_vec_pretty(&settings.engine_config(&dir)).map_err(|e| e.to_string())?,
    )?;
    let exe = std::env::current_exe().map_err(|e| e.to_string())?;
    let sidecar = exe
        .parent()
        .ok_or("Missing executable directory")?
        .join(if cfg!(windows) {
            "chickreomte-cli.exe"
        } else {
            "chickreomte-cli"
        });
    let log_path = dir.join("engine.log");
    private_write(&log_path, b"")?;
    let log = OpenOptions::new()
        .append(true)
        .open(&log_path)
        .map_err(|e| e.to_string())?;
    let mut command = Command::new(sidecar);
    command
        .arg("--conf")
        .arg(config_path)
        .env("CHICKREOMTE_DESKTOP", "1")
        .current_dir(&dir)
        .stdin(Stdio::null())
        .stderr(log.try_clone().map_err(|e| e.to_string())?)
        .stdout(log);
    if let Ok(appdir) = std::env::var("APPDIR") {
        command.env(
            "PATH",
            format!(
                "{appdir}/usr/bin:{}",
                std::env::var("PATH").unwrap_or_default()
            ),
        );
    }
    // Keep the reservation through config/log setup and release it immediately
    // before spawn. The Go sidecar cannot inherit this listener, so a competing
    // process can still win the final race; startup status/logs report that loss.
    drop(listener);
    runtime.engine.start(command)?;
    runtime.port = Some(settings.dashboard_port);
    runtime.dashboard_token = Some(settings.dashboard_token);
    Ok(())
}

#[tauri::command]
fn stop_client(state: State<Shared>) -> Result<(), String> {
    let mut runtime = state.lock().map_err(|e| e.to_string())?;
    runtime.engine.stop()?;
    runtime.port = None;
    runtime.dashboard_token = None;
    Ok(())
}

#[derive(Serialize)]
struct Status {
    running: bool,
    ready: bool,
    log: String,
    version: &'static str,
}

#[tauri::command]
fn client_status(app: tauri::AppHandle, state: State<Shared>) -> Result<Status, String> {
    let mut runtime = state.lock().map_err(|e| e.to_string())?;
    let running = runtime.engine.running()?;
    let ready = running
        && runtime
            .port
            .map(|port| {
                std::net::TcpStream::connect_timeout(
                    &std::net::SocketAddr::from(([127, 0, 0, 1], port)),
                    std::time::Duration::from_millis(50),
                )
                .is_ok()
            })
            .unwrap_or(false);
    let mut bytes = Vec::new();
    if let Ok(mut file) = fs::File::open(data_dir(&app)?.join("engine.log")) {
        let length = file.metadata().map_err(|e| e.to_string())?.len();
        file.seek(SeekFrom::Start(length.saturating_sub(16384)))
            .map_err(|e| e.to_string())?;
        file.take(16384)
            .read_to_end(&mut bytes)
            .map_err(|e| e.to_string())?;
    }
    Ok(Status {
        running,
        ready,
        log: String::from_utf8_lossy(&bytes).into_owned(),
        version: env!("CARGO_PKG_VERSION"),
    })
}

fn dashboard_url(port: u16, token: &str) -> String {
    format!("http://127.0.0.1:{port}/?token={token}")
}

// The sidecar reports running before its dashboard listener is accepting, so
// wait briefly instead of loading an iframe that immediately shows a blank page.
fn wait_dashboard(port: u16) -> Result<(), String> {
    let deadline = Instant::now() + Duration::from_secs(5);
    let address = std::net::SocketAddr::from(([127, 0, 0, 1], port));
    loop {
        if std::net::TcpStream::connect_timeout(&address, Duration::from_millis(100)).is_ok() {
            return Ok(());
        }
        if Instant::now() >= deadline {
            return Err("Dashboard did not become ready in time".into());
        }
        std::thread::sleep(Duration::from_millis(100));
    }
}

fn dashboard_runtime(state: &State<Shared>) -> Result<(u16, String), String> {
    let mut runtime = state.lock().map_err(|e| e.to_string())?;
    if !runtime.engine.running()? {
        return Err("Client is not running".into());
    }
    let port = runtime.port.ok_or("Dashboard is unavailable")?;
    let token = runtime
        .dashboard_token
        .clone()
        .ok_or("Dashboard is unavailable")?;
    Ok((port, token))
}

#[tauri::command]
fn open_dashboard(state: State<Shared>) -> Result<String, String> {
    let (port, token) = dashboard_runtime(&state)?;
    wait_dashboard(port)?;
    Ok(dashboard_url(port, &token))
}

#[tauri::command]
fn open_dashboard_browser(state: State<Shared>) -> Result<(), String> {
    let (port, token) = dashboard_runtime(&state)?;
    wait_dashboard(port)?;
    open::that(dashboard_url(port, &token)).map_err(|e| e.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dashboard_url_carries_the_token() {
        assert_eq!(
            dashboard_url(8080, "0123456789abcdef"),
            "http://127.0.0.1:8080/?token=0123456789abcdef"
        );
    }

    #[test]
    #[cfg(unix)]
    fn private_write_tightens_existing_file_permissions() {
        use std::os::unix::fs::PermissionsExt;

        let nonce = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_nanos();
        let path = std::env::temp_dir().join(format!(
            "chickreomte-private-write-{}-{nonce}.json",
            std::process::id()
        ));
        fs::write(&path, b"old").unwrap();
        fs::set_permissions(&path, fs::Permissions::from_mode(0o644)).unwrap();

        private_write(&path, b"new").unwrap();

        let metadata = fs::metadata(&path).unwrap();
        assert_eq!(metadata.permissions().mode() & 0o777, 0o600);
        assert_eq!(fs::read(&path).unwrap(), b"new");
        let _ = fs::remove_file(path);
    }
}

pub fn run() {
    #[cfg(windows)]
    {
        // The embedded dashboard is served on loopback. WebView2 otherwise
        // inherits the system proxy and can send localhost traffic through it.
        const BYPASS: &str = "--no-proxy-server --proxy-bypass-list=127.0.0.1;localhost";
        let extra = std::env::var("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS").unwrap_or_default();
        let arguments = if extra.contains("--proxy-bypass-list") {
            extra
        } else if extra.trim().is_empty() {
            BYPASS.to_string()
        } else {
            format!("{BYPASS} {extra}")
        };
        std::env::set_var("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", arguments);
    }
    tauri::Builder::default()
        .manage(Shared::default())
        .invoke_handler(tauri::generate_handler![
            load_settings,
            save_settings,
            start_client,
            stop_client,
            client_status,
            open_dashboard,
            open_dashboard_browser
        ])
        .build(tauri::generate_context!())
        .expect("Failed to initialize ChickReomte")
        .run(|app, event| {
            if matches!(event, tauri::RunEvent::Exit) {
                if let Ok(mut runtime) = app.state::<Shared>().lock() {
                    let _ = runtime.engine.stop();
                }
            }
        });
}
