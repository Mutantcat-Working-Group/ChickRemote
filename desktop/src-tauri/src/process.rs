use std::process::{Child, Command};

#[derive(Default)]
pub struct Engine {
    child: Option<Child>,
    #[cfg(unix)]
    watchdog: Option<Child>,
    #[cfg(windows)]
    job: Option<Job>,
}

impl Engine {
    pub fn running(&mut self) -> Result<bool, String> {
        if let Some(child) = &mut self.child {
            if child.try_wait().map_err(|e| e.to_string())?.is_none() {
                return Ok(true);
            }
            self.stop()?;
        }
        Ok(false)
    }

    pub fn start(&mut self, mut command: Command) -> Result<(), String> {
        if self.running()? {
            return Err("Client is already running".into());
        }
        #[cfg(unix)]
        {
            use std::os::unix::process::CommandExt;
            command.process_group(0);
        }
        #[cfg(windows)]
        {
            use std::os::windows::process::CommandExt;
            command.creation_flags(0x08000000); // CREATE_NO_WINDOW
        }
        let child = command
            .spawn()
            .map_err(|e| format!("Cannot start client: {e}"))?;
        self.child = Some(child);
        #[cfg(windows)]
        {
            match Job::attach(self.child.as_ref().unwrap()) {
                Ok(job) => self.job = Some(job),
                Err(error) => {
                    let _ = self.stop();
                    return Err(error);
                }
            }
        }
        #[cfg(unix)]
        {
            let sidecar_pid = self.child.as_ref().unwrap().id();
            match Self::spawn_watchdog(sidecar_pid) {
                Ok(watchdog) => self.watchdog = Some(watchdog),
                Err(error) => {
                    let _ = self.stop();
                    return Err(error);
                }
            }
        }
        Ok(())
    }

    #[cfg(unix)]
    fn spawn_watchdog(sidecar_pid: u32) -> Result<Child, String> {
        use std::os::unix::process::CommandExt;

        // The watchdog has its own process group, so it survives a SIGKILL sent
        // directly to the desktop process. It exits on its own after cleaning up
        // the sidecar, avoiding a second orphan when the parent dies.
        let mut command = Command::new("/bin/sh");
        command
            .args([
                "-c",
                r#"
parent=$1
sidecar=$2
while kill -0 "$parent" 2>/dev/null && kill -0 "$sidecar" 2>/dev/null; do
    sleep 1
done
if kill -0 "$parent" 2>/dev/null; then
    exit 0
fi
kill -KILL "-$sidecar" 2>/dev/null || kill -KILL "$sidecar" 2>/dev/null || true
"#,
                "chickreomte-watchdog",
            ])
            .arg(std::process::id().to_string())
            .arg(sidecar_pid.to_string())
            .stdin(std::process::Stdio::null())
            .stdout(std::process::Stdio::null())
            .stderr(std::process::Stdio::null())
            .process_group(0);
        command.spawn().map_err(|e| e.to_string())
    }

    pub fn stop(&mut self) -> Result<(), String> {
        let mut wait_result = Ok(());
        if let Some(mut child) = self.child.take() {
            #[cfg(unix)]
            unsafe {
                libc::kill(-(child.id() as i32), libc::SIGKILL);
            }
            #[cfg(windows)]
            {
                self.job.take();
            }
            let _ = child.kill();
            wait_result = child.wait().map(|_| ()).map_err(|e| e.to_string());
        }
        #[cfg(unix)]
        if let Some(mut watchdog) = self.watchdog.take() {
            let _ = watchdog.kill();
            let _ = watchdog.wait();
        }
        wait_result
    }
}

impl Drop for Engine {
    fn drop(&mut self) {
        let _ = self.stop();
    }
}

#[cfg(windows)]
struct Job(windows_sys::Win32::Foundation::HANDLE);
#[cfg(windows)]
unsafe impl Send for Job {}
#[cfg(windows)]
impl Job {
    fn attach(child: &Child) -> Result<Self, String> {
        use std::os::windows::io::AsRawHandle;
        use windows_sys::Win32::System::JobObjects::*;
        unsafe {
            let handle = CreateJobObjectW(std::ptr::null(), std::ptr::null());
            if handle.is_null() {
                return Err(std::io::Error::last_os_error().to_string());
            }
            let job = Self(handle);
            let mut limits: JOBOBJECT_EXTENDED_LIMIT_INFORMATION = std::mem::zeroed();
            limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
            if SetInformationJobObject(
                handle,
                JobObjectExtendedLimitInformation,
                &limits as *const _ as _,
                std::mem::size_of_val(&limits) as u32,
            ) == 0
                || AssignProcessToJobObject(handle, child.as_raw_handle() as _) == 0
            {
                return Err(std::io::Error::last_os_error().to_string());
            }
            Ok(job)
        }
    }
}
#[cfg(windows)]
impl Drop for Job {
    fn drop(&mut self) {
        unsafe {
            windows_sys::Win32::Foundation::CloseHandle(self.0);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn missing_binary_returns_error() {
        let mut engine = Engine::default();
        assert!(engine
            .start(std::process::Command::new("/nonexistent/chickreomte-test"))
            .is_err());
        assert!(!engine.running().unwrap());
    }
    #[test]
    #[cfg(unix)]
    fn prevents_duplicate_start_and_reaps_child() {
        let mut engine = Engine::default();
        let mut command = std::process::Command::new("/bin/sh");
        command.args(["-c", "sleep 60"]);
        engine.start(command).unwrap();
        assert!(engine.running().unwrap());
        assert!(engine.start(std::process::Command::new("/bin/sh")).is_err());
        engine.stop().unwrap();
        assert!(!engine.running().unwrap());
        engine.stop().unwrap();
    }

    #[test]
    #[cfg(unix)]
    fn parent_death_kills_sidecar() {
        use std::time::{Duration, Instant};

        let nonce = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .unwrap()
            .as_nanos();
        let pid_file = std::env::temp_dir().join(format!(
            "chickreomte-watchdog-{}-{nonce}.pid",
            std::process::id()
        ));
        let ready_file = pid_file.with_extension("ready");
        let mut helper = std::process::Command::new(std::env::current_exe().unwrap())
            .args([
                "--exact",
                "process::tests::parent_death_watchdog_helper",
                "--nocapture",
            ])
            .env("CHICKREOMTE_WATCHDOG_TEST_HELPER", &pid_file)
            .env("CHICKREOMTE_WATCHDOG_TEST_READY", &ready_file)
            .spawn()
            .unwrap();

        let deadline = Instant::now() + Duration::from_secs(5);
        while !ready_file.exists() {
            if Instant::now() >= deadline {
                let _ = helper.kill();
                let _ = helper.wait();
                let _ = std::fs::remove_file(&ready_file);
                let _ = std::fs::remove_file(&pid_file);
                panic!("watchdog helper did not finish starting its sidecar");
            }
            std::thread::sleep(Duration::from_millis(20));
        }
        let ready = std::fs::read_to_string(&ready_file).unwrap();
        assert_eq!(ready, "ready", "watchdog helper failed: {ready}");
        let sidecar_pid: i32 = std::fs::read_to_string(&pid_file)
            .unwrap()
            .trim()
            .parse()
            .unwrap();

        unsafe {
            libc::kill(helper.id() as i32, libc::SIGKILL);
        }
        helper.wait().unwrap();

        let deadline = Instant::now() + Duration::from_secs(8);
        while process_exists(sidecar_pid) {
            if Instant::now() >= deadline {
                unsafe {
                    libc::kill(-sidecar_pid, libc::SIGKILL);
                    libc::kill(sidecar_pid, libc::SIGKILL);
                }
                let _ = std::fs::remove_file(&ready_file);
                let _ = std::fs::remove_file(&pid_file);
                panic!("sidecar {sidecar_pid} survived parent SIGKILL");
            }
            std::thread::sleep(Duration::from_millis(50));
        }
        let _ = std::fs::remove_file(&ready_file);
        let _ = std::fs::remove_file(&pid_file);
    }

    #[test]
    #[cfg(unix)]
    fn parent_death_watchdog_helper() {
        let (Ok(pid_file), Ok(ready_file)) = (
            std::env::var("CHICKREOMTE_WATCHDOG_TEST_HELPER"),
            std::env::var("CHICKREOMTE_WATCHDOG_TEST_READY"),
        ) else {
            return;
        };
        let mut engine = Engine::default();
        let mut command = std::process::Command::new("/bin/sh");
        command.args(["-c", "echo $$ > \"$1\"; exec sleep 60", "sh"]);
        command.arg(&pid_file);
        if let Err(error) = engine.start(command) {
            let _ = std::fs::write(ready_file, format!("error: {error}"));
            std::process::exit(1);
        }
        let deadline = std::time::Instant::now() + std::time::Duration::from_secs(5);
        loop {
            if let Ok(pid) = std::fs::read_to_string(&pid_file) {
                if !pid.trim().is_empty() {
                    break;
                }
            }
            if std::time::Instant::now() >= deadline {
                let _ = std::fs::write(&ready_file, b"error: sidecar pid was not written");
                std::process::exit(1);
            }
            std::thread::sleep(std::time::Duration::from_millis(20));
        }
        std::fs::write(ready_file, b"ready").unwrap();
        loop {
            std::thread::sleep(std::time::Duration::from_secs(1));
        }
    }

    #[cfg(unix)]
    fn process_exists(pid: i32) -> bool {
        unsafe {
            if libc::kill(pid, 0) == 0 {
                return true;
            }
            std::io::Error::last_os_error().raw_os_error() != Some(libc::ESRCH)
        }
    }
}
