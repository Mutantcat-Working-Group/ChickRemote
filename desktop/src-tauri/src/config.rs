use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::path::Path;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum TlsMode {
    Auto,
    Tls,
    Plain,
}

impl Default for TlsMode {
    fn default() -> Self {
        Self::Auto
    }
}

impl TlsMode {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Auto => "auto",
            Self::Tls => "tls",
            Self::Plain => "plain",
        }
    }
}

impl<'de> Deserialize<'de> for TlsMode {
    fn deserialize<D>(deserializer: D) -> Result<Self, D::Error>
    where
        D: serde::Deserializer<'de>,
    {
        #[derive(Deserialize)]
        #[serde(untagged)]
        enum Wire {
            Bool(bool),
            Mode(String),
        }
        match Wire::deserialize(deserializer)? {
            Wire::Bool(true) => Ok(Self::Tls),
            Wire::Bool(false) => Ok(Self::Plain),
            Wire::Mode(mode) => match mode.as_str() {
                "auto" => Ok(Self::Auto),
                "tls" => Ok(Self::Tls),
                "plain" => Ok(Self::Plain),
                _ => Err(serde::de::Error::custom(format!(
                    "unsupported TLS mode: {mode}"
                ))),
            },
        }
    }
}

#[derive(Clone, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct Settings {
    pub id: String,
    pub server: String,
    pub secret: String,
    pub target: String,
    pub tls: TlsMode,
    pub dashboard_port: u16,
    #[serde(default)]
    pub dashboard_token: String,
}

impl Default for Settings {
    fn default() -> Self {
        Self {
            id: String::new(),
            server: "127.0.0.1:6154".into(),
            secret: String::new(),
            target: String::new(),
            tls: TlsMode::Auto,
            dashboard_port: 8080,
            dashboard_token: String::new(),
        }
    }
}

fn generate_dashboard_token() -> Result<String, String> {
    let mut bytes = [0_u8; 32];
    getrandom::fill(&mut bytes).map_err(|e| format!("Cannot generate dashboard token: {e}"))?;
    let mut token = String::with_capacity(bytes.len() * 2);
    const HEX: &[u8; 16] = b"0123456789abcdef";
    for byte in bytes {
        token.push(HEX[(byte >> 4) as usize] as char);
        token.push(HEX[(byte & 0x0f) as usize] as char);
    }
    Ok(token)
}

impl Settings {
    pub fn ensure_dashboard_token(&mut self) -> Result<(), String> {
        if self.dashboard_token.is_empty() {
            self.dashboard_token = generate_dashboard_token()?;
        }
        Ok(())
    }

    pub fn validate(&self) -> Result<(), String> {
        let valid_id = |s: &str| {
            !s.is_empty()
                && s.len() <= 64
                && s.bytes()
                    .all(|b| b.is_ascii_alphanumeric() || b"-_.".contains(&b))
        };
        if !valid_id(&self.id) {
            return Err("Device ID: use 1-64 letters, numbers, dots, dashes or underscores".into());
        }
        if !self.target.is_empty() && (!valid_id(&self.target) || self.target == self.id) {
            return Err("Target must be a different, valid device ID".into());
        }
        let (host, port) = self
            .server
            .rsplit_once(':')
            .ok_or("Relay address must be host:port")?;
        if host.is_empty()
            || host
                .chars()
                .any(|c| c.is_whitespace() || c == '/' || c == '\\')
            || port.parse::<u16>().unwrap_or(0) == 0
        {
            return Err("Relay address must be host:port with a port between 1 and 65535".into());
        }
        if host.contains(':')
            && !(host.starts_with('[')
                && host.ends_with(']')
                && host[1..host.len() - 1]
                    .parse::<std::net::Ipv6Addr>()
                    .is_ok())
        {
            return Err("IPv6 relay addresses must use [address]:port".into());
        }
        if self.secret.len() < 16 || self.secret.len() > 4096 {
            return Err("Shared secret must contain 16-4096 bytes".into());
        }
        if self.dashboard_port < 1024 {
            return Err("Dashboard port must be between 1024 and 65535".into());
        }
        if !(16..=256).contains(&self.dashboard_token.len())
            || !self
                .dashboard_token
                .bytes()
                .all(|byte| byte.is_ascii_alphanumeric() || b"-_".contains(&byte))
        {
            return Err(
                "Dashboard token must contain 16-256 letters, numbers, dashes or underscores"
                    .into(),
            );
        }
        Ok(())
    }

    pub fn engine_config(&self, dir: &Path) -> Value {
        let rules = if self.target.is_empty() {
            vec![]
        } else {
            vec![
                json!({"name":"desktop", "target":self.target, "type":"vnc", "local_addr":"127.0.0.1", "fps":15}),
            ]
        };
        json!({"id":self.id, "server":self.server, "secret":self.secret,
            "ssl":{"enabled":self.tls != TlsMode::Plain,"insecure":false,"mode":self.tls.as_str()},
            "dashboard":{"enabled":true,"listen":"127.0.0.1","port":self.dashboard_port,"token":self.dashboard_token},
            "link":{"read_timeout":"5s","write_timeout":"5s"},
            "log":{"dir":dir.join("logs"),"size":"10M","rotate":3},
            "codedir":dir.join("code"), "rules":rules})
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn valid() -> Settings {
        Settings {
            id: "local".into(),
            server: "localhost:6154".into(),
            secret: "a sufficiently long secret".into(),
            target: "remote".into(),
            tls: TlsMode::Tls,
            dashboard_port: 8080,
            dashboard_token: generate_dashboard_token().unwrap(),
        }
    }
    #[test]
    fn validates_required_fields_and_ports() {
        assert!(valid().validate().is_ok());
        for server in [
            "localhost",
            "http://localhost:6154",
            "localhost:0",
            "localhost:99999",
        ] {
            let mut config = valid();
            config.server = server.into();
            assert!(config.validate().is_err(), "{server}");
        }
        let mut config = valid();
        config.secret = "short".into();
        assert!(config.validate().is_err());
        config = valid();
        config.target = config.id.clone();
        assert!(config.validate().is_err());
    }
    #[test]
    fn dashboard_config_contains_unique_url_safe_token() {
        let first = valid().engine_config(std::path::Path::new("/tmp"));
        let second = valid().engine_config(std::path::Path::new("/tmp"));
        let token = first["dashboard"]["token"].as_str().unwrap();
        assert_eq!(token.len(), 64);
        assert!(token.bytes().all(|byte| byte.is_ascii_hexdigit()));
        assert_ne!(token, second["dashboard"]["token"].as_str().unwrap());
    }

    #[test]
    fn legacy_settings_without_dashboard_token_can_migrate() {
        let mut settings: Settings = serde_json::from_value(json!({
            "id": "local",
            "server": "localhost:6154",
            "secret": "a sufficiently long secret",
            "target": "remote",
            "tls": true,
            "dashboard_port": 8080
        }))
        .unwrap();
        assert!(settings.dashboard_token.is_empty());
        settings.ensure_dashboard_token().unwrap();
        assert_eq!(settings.dashboard_token.len(), 64);
        assert!(settings.validate().is_ok());
    }

    #[test]
    fn default_tls_mode_is_auto() {
        assert_eq!(Settings::default().tls, TlsMode::Auto);
    }

    #[test]
    fn legacy_boolean_tls_values_migrate() {
        let tls: Settings = serde_json::from_value(json!({
            "id": "local",
            "server": "localhost:6154",
            "secret": "a sufficiently long secret",
            "target": "remote",
            "tls": true,
            "dashboard_port": 8080
        }))
        .unwrap();
        assert_eq!(tls.tls, TlsMode::Tls);
        let plain: Settings = serde_json::from_value(json!({
            "id": "local",
            "server": "localhost:6154",
            "secret": "a sufficiently long secret",
            "target": "remote",
            "tls": false,
            "dashboard_port": 8080
        }))
        .unwrap();
        assert_eq!(plain.tls, TlsMode::Plain);
    }

    #[test]
    fn string_tls_modes_round_trip() {
        for mode in [TlsMode::Auto, TlsMode::Tls, TlsMode::Plain] {
            let mut settings = valid();
            settings.tls = mode;
            let value = serde_json::to_value(&settings).unwrap();
            assert_eq!(value["tls"], mode.as_str());
            let decoded: Settings = serde_json::from_value(value).unwrap();
            assert_eq!(decoded.tls, mode);
        }
    }

    #[test]
    fn generated_config_contains_tls_mode() {
        let mut settings = valid();
        settings.tls = TlsMode::Auto;
        let value = settings.engine_config(std::path::Path::new("/tmp"));
        assert_eq!(value["ssl"]["mode"], "auto");
        assert_eq!(value["ssl"]["enabled"], true);
        assert_eq!(value["ssl"]["insecure"], false);
    }

    #[test]
    fn generated_config_quotes_values_and_limits_listeners() {
        let mut config = valid();
        config.secret = "secret\nwith: \"quotes\"".into();
        let value = config.engine_config(std::path::Path::new("/tmp/app data"));
        assert_eq!(value["secret"], config.secret);
        assert_eq!(value["dashboard"]["listen"], "127.0.0.1");
        assert_eq!(value["rules"][0]["local_addr"], "127.0.0.1");
        assert_eq!(value["ssl"]["insecure"], false);
        config.target.clear();
        assert!(config.engine_config(std::path::Path::new("/tmp"))["rules"]
            .as_array()
            .unwrap()
            .is_empty());
    }
}
