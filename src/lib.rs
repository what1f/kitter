#[macro_use]
extern crate rust_i18n;
rust_i18n::i18n!("locales", fallback = "en");
pub mod adoption;
pub mod agent_plugins;
pub mod agents;
pub mod app_update;
pub mod config;
pub mod data_location;
mod directory_link;
pub mod effective_skills;
pub mod i18n;
pub mod library;
pub mod model;
pub mod preset;
pub mod project;
pub mod source;
pub mod tags;
pub mod themes;
mod trigger;

#[cfg(feature = "desktop")]
pub mod assets;
#[cfg(feature = "desktop")]
mod platform;
#[cfg(feature = "desktop")]
pub mod ui;

pub use config::AppConfig;
pub use library::SkillLibrary;
pub use model::*;

/// The user's home folder, which decides whether an install is global.
///
/// `KITTER_USER_HOME` overrides it so tests and portable setups can use a
/// fixture home. `dirs::home_dir()` is not enough on its own: Windows reads the
/// profile folder from the shell API and ignores `HOME`/`USERPROFILE`.
pub fn user_home() -> Option<std::path::PathBuf> {
    std::env::var_os("KITTER_USER_HOME")
        .filter(|value| !value.is_empty())
        .map(std::path::PathBuf::from)
        .or_else(dirs::home_dir)
}

/// Ensure `std::env::temp_dir()` points to an existing, writable directory.
///
/// Desktop launchers or parent shells can pass down a stale `TMPDIR` whose
/// directory has already been removed, breaking temporary workspaces and child
/// processes (`npx`, `git`). Call once at single-threaded process startup.
pub fn ensure_valid_temp_dir() {
    if is_writable_temp_dir(&std::env::temp_dir()) {
        return;
    }
    let Some(fallback) = fallback_temp_dir() else {
        return;
    };
    #[cfg(unix)]
    // SAFETY: Called once at single-threaded process startup before spawning threads.
    unsafe {
        std::env::set_var("TMPDIR", &fallback);
    }
    #[cfg(windows)]
    // SAFETY: Called once at single-threaded process startup before spawning threads.
    unsafe {
        std::env::set_var("TEMP", &fallback);
        std::env::set_var("TMP", &fallback);
    }
}

fn is_writable_temp_dir(path: &std::path::Path) -> bool {
    path.is_dir()
        && tempfile::Builder::new()
            .prefix(".kitter-probe-")
            .tempfile_in(path)
            .is_ok()
}

fn fallback_temp_dir() -> Option<std::path::PathBuf> {
    #[cfg(target_os = "macos")]
    if let Some(dir) = darwin_user_temp_dir()
        && is_writable_temp_dir(&dir)
    {
        return Some(dir);
    }
    #[cfg(unix)]
    {
        let tmp = std::path::PathBuf::from("/tmp");
        if is_writable_temp_dir(&tmp) {
            return Some(tmp);
        }
    }
    #[cfg(windows)]
    if let Some(cache) = dirs::cache_dir() {
        let dir = cache.join("Kitter").join("tmp");
        if std::fs::create_dir_all(&dir).is_ok() && is_writable_temp_dir(&dir) {
            return Some(dir);
        }
    }
    None
}

#[cfg(target_os = "macos")]
fn darwin_user_temp_dir() -> Option<std::path::PathBuf> {
    use std::ffi::OsString;
    use std::os::unix::ffi::OsStringExt;

    let len = unsafe { libc::confstr(libc::_CS_DARWIN_USER_TEMP_DIR, std::ptr::null_mut(), 0) };
    if len <= 1 {
        return None;
    }
    let mut buf = vec![0u8; len];
    let written = unsafe {
        libc::confstr(
            libc::_CS_DARWIN_USER_TEMP_DIR,
            buf.as_mut_ptr().cast::<libc::c_char>(),
            len,
        )
    };
    if written == 0 || written > len {
        return None;
    }
    while buf.last() == Some(&0) {
        buf.pop();
    }
    if buf.is_empty() {
        return None;
    }
    Some(std::path::PathBuf::from(OsString::from_vec(buf)))
}
