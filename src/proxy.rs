use std::process::Command;

pub(super) fn command(name: &str) -> Command {
    let mut child = crate::source::tool_command(name);
    configure(&mut child);
    child
}

pub(crate) fn configure(child: &mut Command) {
    let setting = crate::AppConfig::load().ok().and_then(|c| c.network_proxy);
    apply(child, setting.as_deref());
}

pub(crate) fn valid(value: &str) -> bool {
    url::Url::parse(value).is_ok_and(|u| {
        matches!(u.scheme(), "http" | "https")
            && u.has_host()
            && u.username().is_empty()
            && u.password().is_none()
            && u.path() == "/"
            && u.query().is_none()
            && u.fragment().is_none()
            && !value.contains(['@', '\\'])
            && value.contains("://")
            && !value.chars().any(char::is_whitespace)
    })
}

fn apply(child: &mut Command, setting: Option<&str>) {
    match setting {
        Some("off") => {
            for key in [
                "http_proxy",
                "https_proxy",
                "HTTP_PROXY",
                "HTTPS_PROXY",
                "ALL_PROXY",
                "all_proxy",
            ] {
                child.env_remove(key);
            }
            child.env("NO_PROXY", "*").env("no_proxy", "*");
        }
        None | Some("system") => {
            #[cfg(target_os = "macos")]
            if let Ok(output) = Command::new("/usr/sbin/scutil").arg("--proxy").output()
                && output.status.success()
            {
                system(child, &String::from_utf8_lossy(&output.stdout), |key| {
                    std::env::var_os(key).is_some()
                });
            }
        }
        Some(value) if valid(value) => {
            for key in ["http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY"] {
                child.env(key, value);
            }
        }
        _ => (),
    }
}

#[cfg(any(target_os = "macos", test))]
fn system(child: &mut Command, text: &str, inherited: impl Fn(&str) -> bool) {
    let fields: std::collections::HashMap<_, _> = text
        .lines()
        .filter_map(|line| line.trim().split_once(" : "))
        .collect();
    let get = |key: &str| fields.get(key).copied().unwrap_or("");
    if get("ProxyAutoConfigEnable") == "1" || get("ProxyAutoDiscoveryEnable") == "1" {
        return;
    }
    let mut applied = false;
    for scheme in ["HTTP", "HTTPS"] {
        let upper = format!("{scheme}_PROXY");
        let lower = upper.to_ascii_lowercase();
        if [&lower, &upper].iter().any(|k| inherited(k))
            || inherited("ALL_PROXY")
            || inherited("all_proxy")
        {
            continue;
        }
        let host = get(&format!("{scheme}Proxy"));
        let port = get(&format!("{scheme}Port"));
        let url = format!("http://{host}:{port}");
        if get(&format!("{scheme}Enable")) == "1"
            && port.parse::<u16>().is_ok_and(|p| p > 0)
            && valid(&url)
        {
            applied = true;
            child.env(lower, &url).env(upper, &url);
        }
    }
    if applied
        && !inherited("no_proxy")
        && !inherited("NO_PROXY")
        && let Some((_, rest)) = text.split_once("ExceptionsList : <array> {")
        && let Some((items, _)) = rest.split_once('}')
    {
        let list = items
            .lines()
            .filter_map(|s| {
                s.split_once(" : ")
                    .map(|(_, v)| v.trim().trim_start_matches("*."))
            })
            .filter(|v| *v != "<local>")
            .collect::<Vec<_>>()
            .join(",");
        if !list.is_empty() {
            child.env("NO_PROXY", &list).env("no_proxy", list);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn manual_proxy_reaches_network_tools() {
        let url = "http://127.0.0.1:7890";
        for name in ["git", "npx", "curl", "claude"] {
            let mut child = crate::source::tool_command(name);
            apply(&mut child, Some(url));
            for key in ["http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY"] {
                assert!(
                    child
                        .get_envs()
                        .any(|(k, v)| k == key && v == Some(url.as_ref()))
                );
            }
        }
    }

    #[test]
    fn system_preserves_explicit_settings() {
        let text = "HTTPEnable : 1
HTTPProxy : localhost
HTTPPort : 8888
HTTPSEnable : 1
HTTPSProxy : localhost
HTTPSPort : 7890
ExceptionsList : <array> {
  0 : localhost
}";
        let mut child = Command::new("git");
        system(&mut child, text, |k| k == "HTTP_PROXY");
        let vars: std::collections::HashMap<_, _> = child
            .get_envs()
            .map(|(k, v)| (k.to_str().unwrap(), v.unwrap().to_str().unwrap()))
            .collect();
        assert_eq!(vars["https_proxy"], "http://localhost:7890");
        assert_eq!(vars["NO_PROXY"], "localhost");
        assert!(!vars.contains_key("http_proxy"));
        let mut pac = Command::new("git");
        system(
            &mut pac,
            &format!("ProxyAutoConfigEnable : 1\n{text}"),
            |_| false,
        );
        assert_eq!(pac.get_envs().count(), 0);
    }

    #[test]
    fn off_bypasses_inherited_proxy() {
        let mut child = Command::new("curl");
        apply(&mut child, Some("off"));
        assert!(
            child
                .get_envs()
                .any(|(k, v)| k == "https_proxy" && v.is_none())
        );
        assert!(
            child
                .get_envs()
                .any(|(k, v)| k == "NO_PROXY" && v == Some("*".as_ref()))
        );
    }
    #[test]
    fn invalid_settings_leave_environment_unchanged() {
        for value in ["http://user:pass@host", "http://host/path", "bad"] {
            let mut child = Command::new("git");
            apply(&mut child, Some(value));
            assert_eq!(child.get_envs().count(), 0);
        }
    }
}
