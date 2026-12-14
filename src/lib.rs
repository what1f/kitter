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
mod proxy;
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
