use std::{
    collections::{BTreeMap, HashMap, HashSet},
    fs,
    hash::{Hash, Hasher},
    path::{Path, PathBuf},
    time::{SystemTime, UNIX_EPOCH},
};

use anyhow::{Context, Result, bail};
use serde::{Deserialize, Serialize};
use walkdir::WalkDir;

use crate::{
    AppConfig, SkillGroup, SkillOrigin, SkillRecord, SkillSource, SkillSourceRecord, SkillSummary,
    TriggerMode, config, trigger::TriggerSource,
};

pub const KITTER_SKILL_STORAGE: &str = "_kitter-builtin";
const KITTER_SKILL_NAME: &str = "kitter";
const KITTER_SKILL_MD: &str = include_str!("../resources/skills/kitter/SKILL.md");
const KITTER_OPENAI_YAML: &str = include_str!("../resources/skills/kitter/agents/openai.yaml");
const KITTER_INSTALL_CLI_MD: &str =
    include_str!("../resources/skills/kitter/references/install-cli.md");
const KITTER_AGENT_PLUGINS_MD: &str =
    include_str!("../resources/skills/kitter/references/agent-plugins.md");
const KITTER_THEMES_MD: &str = include_str!("../resources/skills/kitter/references/themes.md");

#[derive(Clone, Default, Serialize, Deserialize)]
struct Registry {
    #[serde(default)]
    skills: HashMap<String, SkillRecord>,
    #[serde(default)]
    sources: HashMap<String, SkillSourceRecord>,
    #[serde(default)]
    groups: Vec<SkillGroup>,
    #[serde(default)]
    source_groups_migrated: bool,
    #[serde(default)]
    adopted_sources: HashMap<String, AdoptedSource>,
    #[serde(default)]
    trigger_overrides: HashMap<String, TriggerOverride>,
    #[serde(default)]
    remote_skill_sources: HashMap<String, crate::source::remote::RemoteSkill>,
}

#[derive(Clone, Serialize, Deserialize)]
struct TriggerOverride {
    mode: TriggerMode,
    source: TriggerSource,
}

#[derive(Clone, Serialize, Deserialize)]
struct AdoptedSource {
    source: PathBuf,
    references: Vec<crate::adoption::SkillReference>,
    #[serde(default)]
    previous_library: Option<PathBuf>,
}

pub struct SkillLibrary {
    pub config: AppConfig,
    registry: Registry,
    data_dir: PathBuf,
}

impl SkillLibrary {
    pub fn open() -> Result<Self> {
        Self::open_in(config::app_data_dir())
    }

    pub fn open_in(data_dir: impl Into<PathBuf>) -> Result<Self> {
        let data_dir = data_dir.into();
        let config = AppConfig::load_from(&data_dir)?;
        fs::create_dir_all(&config.library_dir)?;
        ensure_builtin_skill(&config.library_dir)?;
        let path = data_dir.join("registry.json");
        let mut registry: Registry = if path.exists() {
            serde_json::from_slice(&fs::read(path)?)?
        } else {
            Registry::default()
        };
        let mut changed = false;
        let builtin = registry
            .skills
            .entry(KITTER_SKILL_STORAGE.to_string())
            .or_insert_with(|| {
                changed = true;
                SkillRecord {
                    name: KITTER_SKILL_NAME.to_string(),
                    storage_name: KITTER_SKILL_STORAGE.to_string(),
                    description: String::new(),
                    custom_description: None,
                    origin: SkillOrigin::Builtin,
                    update_available: false,
                    group_id: None,
                    last_operated_at: u64::MAX,
                }
            });
        if builtin.name != KITTER_SKILL_NAME
            || builtin.storage_name != KITTER_SKILL_STORAGE
            || !builtin.origin.is_builtin()
            || builtin.update_available
            || builtin.group_id.is_some()
            || builtin.last_operated_at != u64::MAX
        {
            builtin.name = KITTER_SKILL_NAME.to_string();
            builtin.storage_name = KITTER_SKILL_STORAGE.to_string();
            builtin.origin = SkillOrigin::Builtin;
            builtin.update_available = false;
            builtin.group_id = None;
            builtin.last_operated_at = u64::MAX;
            changed = true;
        }
        for (storage_name, record) in registry.skills.iter_mut() {
            if record.storage_name.is_empty() {
                record.storage_name = storage_name.clone();
                changed = true;
            }
        }
        for record in registry.skills.values() {
            let source = record.origin.source();
            let source_record = registry.sources.entry(source.key()).or_insert_with(|| {
                changed = true;
                SkillSourceRecord {
                    source: source.clone(),
                    discovered_skills: Vec::new(),
                    added_skills: Vec::new(),
                }
            });
            if !source_record.discovered_skills.contains(&record.name) {
                source_record.discovered_skills.push(record.name.clone());
                changed = true;
            }
            if !source_record.added_skills.contains(&record.name) {
                source_record.added_skills.push(record.name.clone());
                changed = true;
            }
        }
        if !registry.source_groups_migrated {
            if registry.groups.is_empty() {
                let mut source_skills = BTreeMap::<String, (SkillSource, Vec<String>)>::new();
                for (storage_name, record) in &registry.skills {
                    let source = record.origin.source();
                    let source_key = source.key();
                    source_skills
                        .entry(source_key)
                        .or_insert_with(|| (source.clone(), Vec::new()))
                        .1
                        .push(storage_name.clone());
                }
                let mut used_names = HashSet::new();
                for (source_key, (source, storage_names)) in source_skills {
                    if source_key == "unknown" || storage_names.len() < 2 {
                        continue;
                    }
                    let name = unique_group_name(&source.label(), &mut used_names);
                    let id = migrated_group_id(&source_key, &registry.groups);
                    registry.groups.push(SkillGroup {
                        id: id.clone(),
                        name,
                        created_at: operation_stamp(),
                    });
                    for storage_name in storage_names {
                        if let Some(record) = registry.skills.get_mut(&storage_name) {
                            record.group_id = Some(id.clone());
                        }
                    }
                }
            }
            registry.source_groups_migrated = true;
            changed = true;
        }
        let group_ids = registry
            .groups
            .iter()
            .map(|group| group.id.as_str())
            .collect::<HashSet<_>>();
        for record in registry.skills.values_mut() {
            if record
                .group_id
                .as_deref()
                .is_some_and(|group_id| !group_ids.contains(group_id))
            {
                record.group_id = None;
                changed = true;
            }
        }
        if changed {
            for source in registry.sources.values_mut() {
                source.discovered_skills.sort();
                source.added_skills.sort();
            }
        }
        if let Some(override_entry) = registry.trigger_overrides.get_mut(KITTER_SKILL_STORAGE) {
            let builtin_source = TriggerSource {
                skill_md: KITTER_SKILL_MD.to_string(),
                openai_yaml: Some(KITTER_OPENAI_YAML.to_string()),
            };
            if override_entry.source != builtin_source {
                override_entry.source = builtin_source;
                changed = true;
            }
            override_entry
                .source
                .render(override_entry.mode)?
                .write(&config.library_dir.join(KITTER_SKILL_STORAGE))?;
        }
        let library = Self {
            config,
            registry,
            data_dir,
        };
        if changed {
            library.save()?;
        }
        Ok(library)
    }

    pub fn save(&self) -> Result<()> {
        self.config.save_to(&self.data_dir)?;
        config::save_json(&self.data_dir.join("registry.json"), &self.registry)
    }

    pub fn data_dir(&self) -> &Path {
        &self.data_dir
    }

    pub(crate) fn remote_skill_source(
        &self,
        record: &SkillRecord,
    ) -> Option<&crate::source::remote::RemoteSkill> {
        self.registry
            .remote_skill_sources
            .get(&record.identity_key())
    }

    pub(crate) fn set_remote_skill_source(
        &mut self,
        identity: String,
        source: crate::source::remote::RemoteSkill,
    ) -> Result<()> {
        self.registry.remote_skill_sources.insert(identity, source);
        self.save()
    }

    pub(crate) fn apply_update_results(
        &mut self,
        results: &[(SkillRecord, bool)],
    ) -> Result<usize> {
        // A check may take seconds. Preserve library changes made while it ran.
        let mut latest = Self::open_in(self.data_dir.clone())?;
        let mut available_count = 0;
        for (checked, available) in results {
            if let Some(record) = latest.registry.skills.get_mut(&checked.storage_name)
                && record.identity_key() == checked.identity_key()
                && record.last_operated_at == checked.last_operated_at
            {
                record.update_available = *available;
                available_count += usize::from(*available);
            }
        }
        latest.save()?;
        *self = latest;
        Ok(available_count)
    }

    pub fn trigger_mode_by_storage(&self, storage_name: &str) -> TriggerMode {
        self.registry
            .trigger_overrides
            .get(storage_name)
            .map(|entry| entry.mode)
            .unwrap_or_default()
    }

    pub(crate) fn trigger_source_by_storage(&self, storage_name: &str) -> Option<&TriggerSource> {
        self.registry
            .trigger_overrides
            .get(storage_name)
            .map(|entry| &entry.source)
    }

    pub fn set_trigger_mode_by_storage(
        &mut self,
        storage_name: &str,
        mode: TriggerMode,
    ) -> Result<()> {
        let path = self.skill_path_by_storage(storage_name)?;
        if self.is_linked_source(storage_name) {
            bail!(t!("errors.trigger_unsupported").to_string());
        }
        let before = TriggerSource::read(&path)?;
        let source = self
            .registry
            .trigger_overrides
            .get(storage_name)
            .map(|entry| entry.source.clone())
            .unwrap_or_else(|| before.clone());
        let rendered = source.render(mode)?;
        let previous = self.registry.trigger_overrides.get(storage_name).cloned();
        let result = (|| -> Result<()> {
            rendered.write(&path)?;
            if mode == TriggerMode::FollowSkill {
                self.registry.trigger_overrides.remove(storage_name);
            } else {
                self.registry
                    .trigger_overrides
                    .insert(storage_name.to_string(), TriggerOverride { mode, source });
            }
            self.save()
        })();
        if let Err(error) = result {
            before.write(&path)?;
            if let Some(previous) = previous {
                self.registry
                    .trigger_overrides
                    .insert(storage_name.to_string(), previous);
            } else {
                self.registry.trigger_overrides.remove(storage_name);
            }
            return Err(error);
        }
        Ok(())
    }

    pub fn list(&self) -> Result<Vec<SkillSummary>> {
        let mut result = vec![];
        let home = crate::user_home().map(|dir| dunce::canonicalize(&dir).unwrap_or(dir));
        let installed = self
            .config
            .recent_projects
            .iter()
            .filter(|project| {
                let canonical = dunce::canonicalize(project).unwrap_or_else(|_| project.to_path_buf());
                home.as_ref() != Some(&canonical)
            })
            .map(|project| crate::project::installed_sources(project))
            .collect::<Vec<_>>();
        for entry in fs::read_dir(&self.config.library_dir)? {
            let entry = entry?;
            let path = entry.path();
            if !path.is_dir() || !path.join("SKILL.md").is_file() {
                continue;
            }
            let storage_name = entry.file_name().to_string_lossy().into_owned();
            let (_, description, version) =
                read_frontmatter_details(&path.join("SKILL.md")).unwrap_or_default();
            let mut record = self
                .registry
                .skills
                .get(&storage_name)
                .cloned()
                .unwrap_or_else(|| SkillRecord {
                    name: storage_name.clone(),
                    storage_name: storage_name.clone(),
                    description: String::new(),
                    custom_description: None,
                    origin: SkillOrigin::Unknown,
                    update_available: false,
                    group_id: None,
                    last_operated_at: 0,
                });
            if record.storage_name.is_empty() {
                record.storage_name = storage_name.clone();
            }
            let original_description = description.unwrap_or_default();
            record.description = record
                .custom_description
                .clone()
                .unwrap_or_else(|| original_description.clone());
            result.push(SkillSummary {
                original_description,
                version,
                installed_projects: path.canonicalize().map_or(0, |source| {
                    installed
                        .iter()
                        .filter(|sources| sources.contains(&source))
                        .count()
                }),
                record,
                manual_only: crate::effective_skills::is_manual_skill(&path),
                path,
            });
        }
        result.sort_by(|a, b| {
            b.record
                .origin
                .is_builtin()
                .cmp(&a.record.origin.is_builtin())
                .then_with(|| a.record.name.cmp(&b.record.name))
        });
        Ok(result)
    }

    #[cfg(test)]
    fn install_count(&self, _name: &str, source: &Path) -> usize {
        let Ok(source) = source.canonicalize() else {
            return 0;
        };
        self.config
            .recent_projects
            .iter()
            .filter(|project| crate::project::installed_sources(project).contains(&source))
            .count()
    }

    pub fn skill_path(&self, name: &str) -> Result<PathBuf> {
        Ok(self.resolve_skill(name)?.path)
    }

    /// Resolve a user-facing Skill selector. Display names must be unique;
    /// `id:<storage-name>` explicitly selects one of several same-named Skills.
    pub fn resolve_skill(&self, selector: &str) -> Result<SkillSummary> {
        if let Some(storage_name) = selector.strip_prefix("id:") {
            validate_name(storage_name)?;
            return self
                .list()?
                .into_iter()
                .find(|skill| skill.record.storage_name == storage_name)
                .with_context(|| {
                    crate::user_error!("errors.skill_missing_notice")
                        .detail(t!("errors.skill_not_found", name = selector).to_string())
                });
        }
        validate_name(selector)?;
        let skills = self.list()?;
        let matches = skills
            .into_iter()
            .filter(|skill| skill.record.name == selector)
            .collect::<Vec<_>>();
        match matches.as_slice() {
            [skill] => Ok(skill.clone()),
            [] => bail!(
                crate::user_error!("errors.skill_missing_notice")
                    .detail(t!("errors.skill_not_found", name = selector).to_string())
            ),
            _ => bail!(t!("errors.skill_id_required").to_string()),
        }
    }

    pub fn skill_path_by_storage(&self, storage_name: &str) -> Result<PathBuf> {
        validate_name(storage_name)?;
        let path = self.config.library_dir.join(storage_name);
        if !path.join("SKILL.md").is_file() {
            bail!(
                crate::user_error!("errors.skill_missing_notice")
                    .detail(t!("errors.skill_not_found", name = storage_name).to_string())
            );
        }
        Ok(path)
    }

    pub fn files(&self, name: &str) -> Result<Vec<PathBuf>> {
        let root = self.skill_path(name)?;
        self.files_in(&root)
    }

    pub fn files_by_storage(&self, storage_name: &str) -> Result<Vec<PathBuf>> {
        let root = self.skill_path_by_storage(storage_name)?;
        self.files_in(&root)
    }

    fn files_in(&self, root: &Path) -> Result<Vec<PathBuf>> {
        let mut files = WalkDir::new(&root)
            .follow_links(false)
            .into_iter()
            .filter_map(Result::ok)
            .filter(|entry| entry.file_type().is_file())
            .filter_map(|entry| entry.path().strip_prefix(&root).ok().map(Path::to_path_buf))
            .collect::<Vec<_>>();
        files.sort();
        Ok(files)
    }

    pub fn read_file(&self, name: &str, relative: &Path) -> Result<String> {
        let root = self.skill_path(name)?.canonicalize()?;
        self.read_file_in(&root, relative)
    }

    pub fn read_file_by_storage(&self, storage_name: &str, relative: &Path) -> Result<String> {
        let root = self.skill_path_by_storage(storage_name)?.canonicalize()?;
        self.read_file_in(&root, relative)
    }

    fn read_file_in(&self, root: &Path, relative: &Path) -> Result<String> {
        let path = root.join(relative).canonicalize()?;
        if !path.starts_with(&root) {
            crate::user_bail!("errors.file_outside_skill");
        }
        fs::read_to_string(path).context(crate::user_error!("errors.file_preview_unavailable"))
    }

    pub fn import(&mut self, source: &Path, mut record: SkillRecord) -> Result<()> {
        if !source.join("SKILL.md").is_file() {
            crate::user_bail!("errors.skill_marker_missing");
        }
        validate_name(&record.name)?;
        let local_source = if matches!(record.origin, SkillOrigin::Local { .. }) {
            let source = source.canonicalize()?;
            if let SkillOrigin::Local { path, .. } = &mut record.origin {
                *path = source.clone();
            }
            Some(source)
        } else {
            None
        };
        let identity = record.identity_key();
        let existing = self
            .registry
            .skills
            .values()
            .find(|existing| existing.identity_key() == identity)
            .cloned();
        let storage_name = existing
            .as_ref()
            .map(|record| record.storage_name.clone())
            .unwrap_or_else(|| self.storage_name_for(&record.name, &identity));
        let destination = self.config.library_dir.join(&storage_name);
        let restoring = existing.is_some();
        if let Some(mut existing) = existing {
            // A registry entry alone does not mean its files are still present.
            // Repair missing or empty destinations; never overwrite unrecognized files.
            match destination.symlink_metadata() {
                Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
                Err(error) => return Err(error.into()),
                Ok(metadata)
                    if metadata.is_dir()
                        && crate::directory_link::inspect(&destination)?.is_none()
                        && fs::read_dir(&destination)?.next().is_none() =>
                {
                    // A failed junction removal can leave an empty directory.
                    fs::remove_dir(&destination)?;
                }
                Ok(_) => {
                    bail!(t!("errors.location_occupied", path = destination.display()).to_string())
                }
            }
            existing.origin = record.origin;
            existing.description = record.description;
            existing.update_available = false;
            if record.group_id.is_some() {
                existing.group_id = record.group_id;
            }
            record = existing;
        }
        let mut restored_override = None;
        let local_copy = matches!(
            record.origin,
            SkillOrigin::Local {
                install_mode: crate::LocalInstallMode::Copy,
                ..
            }
        );
        if let Some(source) = &local_source
            && !local_copy
        {
            crate::directory_link::create(source, &destination)?;
            record.update_available = false;
        } else {
            let staging = tempfile::Builder::new()
                .prefix(".kitter-import-")
                .tempdir_in(&self.config.library_dir)?;
            let staged = staging.path().join("skill");
            if local_copy {
                crate::source::local::copy_tree(source, &staged)?;
                if let SkillOrigin::Local { source_hash, .. } = &mut record.origin {
                    *source_hash = Some(crate::source::local::tree_hash(&staged)?);
                }
            } else {
                copy_tree(source, &staged)?;
            }
            if restoring && let Some(previous) = self.registry.trigger_overrides.get(&storage_name)
            {
                let source = TriggerSource::read(&staged)?;
                source.render(previous.mode)?.write(&staged)?;
                restored_override = Some(TriggerOverride {
                    mode: previous.mode,
                    source,
                });
            }
            fs::rename(staged, &destination)?;
        }
        record.storage_name = storage_name.clone();
        if restoring || record.last_operated_at == 0 {
            record.last_operated_at = operation_stamp();
        }
        if record.group_id.as_deref().is_some_and(|group_id| {
            !self
                .registry
                .groups
                .iter()
                .any(|group| group.id == group_id)
        }) {
            record.group_id = None;
        }
        let before = self.registry.clone();
        if let Some(override_entry) = restored_override {
            self.registry
                .trigger_overrides
                .insert(storage_name.clone(), override_entry);
        } else if !restoring {
            self.registry.trigger_overrides.remove(&storage_name);
        }
        self.registry.skills.insert(storage_name, record);
        if let Err(error) = self.save() {
            self.registry = before;
            if let Some(link) = crate::directory_link::inspect(&destination)? {
                crate::directory_link::remove(&destination, link)?;
            } else {
                fs::remove_dir_all(&destination)?;
            }
            return Err(error);
        }
        Ok(())
    }

    pub(crate) fn contains_identity(&self, identity: &str) -> bool {
        self.registry.skills.values().any(|record| {
            record.identity_key() == identity
                && self
                    .config
                    .library_dir
                    .join(&record.storage_name)
                    .join("SKILL.md")
                    .is_file()
        })
    }

    /// Adopt one source and its observed links as a single recoverable operation.
    /// Source files and native plugin registries are never written here.
    pub fn adopt(
        &mut self,
        candidate: &crate::adoption::AdoptionCandidate,
        references: &[crate::adoption::SkillReference],
    ) -> Result<String> {
        use crate::{adoption, directory_link};
        candidate.verify()?;
        if let Some(issue) = &candidate.issue {
            bail!(issue.clone());
        }
        validate_name(&candidate.name)?;
        let mut seen = HashSet::new();
        let references = references
            .iter()
            .filter(|r| seen.insert(crate::project::installation_key(&r.path)))
            .cloned()
            .collect::<Vec<_>>();
        for reference in &references {
            adoption::validate_reference(reference)?;
        }
        let before = self.registry.clone();
        let identity = candidate.identity();
        let existing = self
            .registry
            .skills
            .values()
            .find(|r| r.identity_key() == identity)
            .cloned();
        let storage = existing
            .as_ref()
            .map(|r| r.storage_name.clone())
            .unwrap_or_else(|| self.storage_name_for(&candidate.name, &identity));
        if self.registry.trigger_overrides.contains_key(&storage) {
            crate::user_bail!("errors.trigger_follow_required");
        }
        let destination = self.config.library_dir.join(&storage);
        let already_points_here =
            destination.canonicalize().ok().as_ref() == Some(&candidate.source);
        let mut backup = None;
        let mut created = false;
        let mut changed = Vec::new();
        let result = (|| -> Result<()> {
            // Resolve all snapshots before changing anything. A link can point through
            // another reference or through the library entry that this operation switches.
            for reference in &references {
                if reference.kind != adoption::ReferenceKind::Link {
                    continue;
                }
                if crate::project::installation_key(&reference.path) == candidate.source {
                    continue;
                }
                let current = directory_link::inspect(&reference.path)?
                    .context(crate::user_error!("errors.reference_changed_notice"))?;
                if Some(&current.target) != reference.original_target.as_ref() {
                    bail!(
                        crate::user_error!("errors.skill_changed_notice").detail(
                            t!(
                                "errors.reference_changed_detail",
                                path = reference.path.display()
                            )
                            .to_string()
                        )
                    );
                }
                if reference.original_target.as_ref() != Some(&candidate.source) {
                    adoption::replace_link(&reference.path, &candidate.source)?;
                    changed.push(reference.clone());
                }
                if reference.path.canonicalize()? != candidate.source {
                    bail!(
                        crate::user_error!("errors.skill_changed_notice").detail(
                            t!(
                                "errors.reference_verify_failed",
                                path = reference.path.display()
                            )
                            .to_string()
                        )
                    );
                }
            }
            if !already_points_here {
                if destination.symlink_metadata().is_ok() {
                    // Keep an existing Kitter materialization recoverable, never overwrite it.
                    let parent = self.config.library_dir.join(".adoption-backups");
                    fs::create_dir_all(&parent)?;
                    let dir = tempfile::Builder::new()
                        .prefix("source-")
                        .tempdir_in(&parent)?
                        .keep();
                    let old = dir.join(&storage);
                    fs::rename(&destination, &old)?;
                    backup = Some(old);
                }
                directory_link::create(&candidate.source, &destination)?;
                created = true;
            }
            let mut record = candidate.record();
            record.storage_name = storage.clone();
            record.group_id = existing.as_ref().and_then(|r| r.group_id.clone());
            record.custom_description =
                existing.as_ref().and_then(|r| r.custom_description.clone());
            record.last_operated_at = operation_stamp();
            let source = record.origin.source();
            let source_record = self
                .registry
                .sources
                .entry(source.key())
                .or_insert_with(|| SkillSourceRecord {
                    source: source.clone(),
                    discovered_skills: Vec::new(),
                    added_skills: Vec::new(),
                });
            for list in [
                &mut source_record.discovered_skills,
                &mut source_record.added_skills,
            ] {
                if !list.contains(&record.name) {
                    list.push(record.name.clone());
                    list.sort();
                }
            }
            self.registry.skills.insert(storage.clone(), record);
            let mut owned = self
                .registry
                .adopted_sources
                .get(&storage)
                .map(|s| s.references.clone())
                .unwrap_or_default();
            for mut reference in references.clone() {
                if reference.kind != adoption::ReferenceKind::Link {
                    continue;
                }
                reference.source = candidate.source.clone();
                reference.original_target = Some(candidate.source.clone());
                owned.retain(|r| {
                    crate::project::installation_key(&r.path)
                        != crate::project::installation_key(&reference.path)
                });
                owned.push(reference);
            }
            self.registry.adopted_sources.insert(
                storage.clone(),
                AdoptedSource {
                    source: candidate.source.clone(),
                    references: owned,
                    previous_library: backup.clone().or_else(|| {
                        before
                            .adopted_sources
                            .get(&storage)
                            .and_then(|s| s.previous_library.clone())
                    }),
                },
            );
            self.save()?;
            Ok(())
        })();
        if let Err(error) = result {
            let mut failures = adoption::rollback_links(&changed);
            if created {
                if let Ok(Some(link)) = directory_link::inspect(&destination) {
                    if let Err(e) = directory_link::remove(&destination, link) {
                        failures.push(e.to_string());
                    }
                }
            }
            if let Some(path) = &backup {
                if let Err(e) = fs::rename(path, &destination) {
                    failures.push(e.to_string());
                }
            }
            self.registry = before;
            if failures.is_empty() {
                return Err(error);
            }
            bail!(
                t!(
                    "errors.rollback_incomplete",
                    error = error,
                    failures = failures.join(t!("errors.separator").as_ref())
                )
                .to_string()
            );
        }
        Ok(storage)
    }

    pub fn is_linked_source(&self, storage_name: &str) -> bool {
        crate::directory_link::inspect(&self.config.library_dir.join(storage_name))
            .ok()
            .flatten()
            .is_some()
    }

    pub fn replace(&mut self, source: &Path, record: SkillRecord) -> Result<()> {
        let storage_name = if record.storage_name.is_empty() {
            record.name.clone()
        } else {
            record.storage_name.clone()
        };
        self.replace_by_storage(source, storage_name, record)
    }

    pub fn replace_by_storage(
        &mut self,
        source: &Path,
        storage_name: String,
        mut record: SkillRecord,
    ) -> Result<()> {
        record.custom_description = self
            .registry
            .skills
            .get(&storage_name)
            .and_then(|existing| existing.custom_description.clone());
        if self.is_linked_source(&storage_name) {
            crate::user_bail!("errors.linked_update_required");
        }
        let affected_projects = self
            .config
            .recent_projects
            .iter()
            .filter(|project| {
                crate::project::is_installed_any_from_path(
                    project,
                    &record.name,
                    &self.config.library_dir.join(&storage_name),
                )
            })
            .cloned()
            .collect::<Vec<_>>();
        let destination = self.skill_path_by_storage(&storage_name)?;
        let backup = destination.with_extension("kitter-backup");
        if backup.exists() {
            fs::remove_dir_all(&backup)?;
        }
        fs::rename(&destination, &backup)?;
        let previous_registry = self.registry.clone();
        let previous_config = self.config.clone();
        let result = (|| -> Result<()> {
            if matches!(
                record.origin,
                SkillOrigin::Local {
                    install_mode: crate::LocalInstallMode::Copy,
                    ..
                }
            ) {
                crate::source::local::copy_tree(source, &destination)?;
            } else {
                copy_tree(source, &destination)?;
            }
            if let Some(override_entry) = self.registry.trigger_overrides.get_mut(&storage_name) {
                override_entry.source = TriggerSource::read(&destination)?;
                override_entry
                    .source
                    .render(override_entry.mode)?
                    .write(&destination)?;
            }
            record.storage_name = storage_name.clone();
            record.last_operated_at = operation_stamp();
            self.registry.skills.insert(storage_name, record);
            for project in affected_projects {
                self.config.touch_project(&project);
            }
            self.save()
        })();
        if let Err(error) = result {
            let _ = fs::remove_dir_all(&destination);
            fs::rename(&backup, &destination)?;
            self.registry = previous_registry;
            self.config = previous_config;
            return Err(error);
        }
        fs::remove_dir_all(backup)?;
        Ok(())
    }

    pub fn removal_record(&self, selector: &str) -> Result<SkillRecord> {
        if let Some(record) = self.registry.skills.get(selector) {
            return Ok(record.clone());
        }
        let matches = self
            .registry
            .skills
            .values()
            .filter(|record| record.name == selector)
            .collect::<Vec<_>>();
        match matches.as_slice() {
            [record] => Ok((*record).clone()),
            [] => self.record(selector),
            _ => bail!(t!("errors.skill_id_required").to_string()),
        }
    }

    pub fn remove(&mut self, name: &str) -> Result<()> {
        let record = self.removal_record(name)?;
        self.remove_by_storage(&record.storage_name)
    }

    pub fn remove_by_storage(&mut self, storage_name: &str) -> Result<()> {
        let record = self.record_by_storage(storage_name)?;
        if record.origin.is_builtin() {
            crate::user_bail!("errors.builtin_delete_protected");
        }
        let source_key = record.origin.source().key();
        validate_name(storage_name)?;
        let path = self.config.library_dir.join(storage_name);
        let affected_projects = self
            .config
            .recent_projects
            .iter()
            .filter(|project| {
                crate::project::is_installed_any_from_path(project, &record.name, &path)
            })
            .cloned()
            .collect::<Vec<_>>();
        let mut presets = crate::preset::PresetStore::open_in(&self.data_dir)?;
        for project in &self.config.recent_projects {
            crate::project::uninstall_all_from_path(project, &record.name, &path)?;
        }
        // Presets can install into projects Kitter has not otherwise opened.
        for project in presets.projects() {
            crate::project::uninstall_all_from_path(&project, &record.name, &path)?;
        }
        if let Some(home) = crate::user_home() {
            crate::project::uninstall_all_from_path(&home, &record.name, &path)?;
        }
        if let Some(adopted) = self.registry.adopted_sources.get(storage_name) {
            for reference in &adopted.references {
                if reference.kind != crate::adoption::ReferenceKind::Link {
                    continue;
                }
                if let Some(link) = crate::directory_link::inspect(&reference.path)? {
                    // Never remove a reference that another tool/user has repointed.
                    if reference.path.canonicalize().ok().as_ref() == Some(&adopted.source) {
                        crate::directory_link::remove(&reference.path, link)?;
                    }
                }
            }
        }
        if let Some(link) = crate::directory_link::inspect(&path)? {
            crate::directory_link::remove(&path, link)?;
        } else {
            match fs::remove_dir_all(&path) {
                Ok(()) => {}
                Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
                Err(error) => return Err(error.into()),
            }
        }
        presets.forget_skill(storage_name)?;
        self.registry
            .remote_skill_sources
            .remove(&record.identity_key());
        self.registry.skills.remove(storage_name);
        self.registry.adopted_sources.remove(storage_name);
        self.registry.trigger_overrides.remove(storage_name);
        if let Some(source) = self.registry.sources.get_mut(&source_key) {
            source.added_skills.retain(|skill| skill != &record.name);
        }
        for project in affected_projects {
            self.config.touch_project(&project);
        }
        self.save()
    }

    pub fn record_source(
        &mut self,
        source: SkillSource,
        mut discovered_skills: Vec<String>,
        added_skills: impl IntoIterator<Item = String>,
    ) -> Result<()> {
        discovered_skills.sort();
        discovered_skills.dedup();
        let key = source.key();
        let record = self
            .registry
            .sources
            .entry(key)
            .or_insert_with(|| SkillSourceRecord {
                source: source.clone(),
                discovered_skills: Vec::new(),
                added_skills: Vec::new(),
            });
        record.source = source;
        record.discovered_skills = discovered_skills;
        record.added_skills.extend(added_skills);
        record.added_skills.sort();
        record.added_skills.dedup();
        self.save()
    }

    pub fn source_records(&self) -> Vec<SkillSourceRecord> {
        let mut sources = self.registry.sources.values().cloned().collect::<Vec<_>>();
        sources.sort_by_key(|source| source.source.label());
        sources
    }

    pub fn groups(&self) -> Vec<SkillGroup> {
        self.registry.groups.clone()
    }

    pub fn move_group(&mut self, id: &str, target: &str, after: bool) -> Result<bool> {
        let groups = &mut self.registry.groups;
        let Some(from) = groups.iter().position(|group| group.id == id) else {
            return Ok(false);
        };
        let Some(to) = groups.iter().position(|group| group.id == target) else {
            return Ok(false);
        };
        if from == to {
            return Ok(false);
        }
        let insert = to + usize::from(after) - usize::from(from < to);
        if from == insert {
            return Ok(false);
        }
        let previous = groups.clone();
        let group = groups.remove(from);
        groups.insert(insert, group);
        if let Err(error) = self.save() {
            self.registry.groups = previous;
            return Err(error);
        }
        Ok(true)
    }

    pub fn ensure_group(&mut self, name: &str) -> Result<String> {
        let name = normalize_group_name(name)?;
        if let Some(group) = self
            .registry
            .groups
            .iter()
            .find(|group| group.name.eq_ignore_ascii_case(&name))
        {
            return Ok(group.id.clone());
        }
        let id = self.new_group_id();
        self.registry.groups.push(SkillGroup {
            id: id.clone(),
            name,
            created_at: operation_stamp(),
        });
        self.save()?;
        Ok(id)
    }

    pub fn create_group(&mut self, name: &str) -> Result<SkillGroup> {
        let name = normalize_group_name(name)?;
        if self
            .registry
            .groups
            .iter()
            .any(|group| group.name.eq_ignore_ascii_case(&name))
        {
            crate::user_bail!("errors.group_duplicate");
        }
        let group = SkillGroup {
            id: self.new_group_id(),
            name,
            created_at: operation_stamp(),
        };
        self.registry.groups.push(group.clone());
        self.save()?;
        Ok(group)
    }

    pub fn rename_group(&mut self, id: &str, name: &str) -> Result<()> {
        let name = normalize_group_name(name)?;
        if self
            .registry
            .groups
            .iter()
            .any(|group| group.id != id && group.name.eq_ignore_ascii_case(&name))
        {
            crate::user_bail!("errors.group_duplicate");
        }
        let group = self
            .registry
            .groups
            .iter_mut()
            .find(|group| group.id == id)
            .context(crate::user_error!("errors.group_missing"))?;
        group.name = name;
        self.save()
    }

    pub fn assign_group(&mut self, skill: &str, group_id: Option<&str>) -> Result<()> {
        if self.registry.skills.contains_key(skill) {
            return self.assign_group_by_storage(skill, group_id);
        }
        let record = self.record(skill)?;
        self.assign_group_by_storage(&record.storage_name, group_id)
    }

    pub fn delete_group(&mut self, id: &str, delete_skills: bool) -> Result<Vec<String>> {
        let storage_names = self
            .registry
            .skills
            .values()
            .filter(|record| record.group_id.as_deref() == Some(id))
            .map(|record| {
                if record.storage_name.is_empty() {
                    record.name.clone()
                } else {
                    record.storage_name.clone()
                }
            })
            .collect::<Vec<_>>();
        if delete_skills {
            for storage_name in &storage_names {
                self.remove_by_storage(storage_name)?;
            }
        } else {
            for record in self.registry.skills.values_mut() {
                if record.group_id.as_deref() == Some(id) {
                    record.group_id = None;
                    record.last_operated_at = operation_stamp();
                }
            }
        }
        self.registry.groups.retain(|group| group.id != id);
        self.save()?;
        Ok(storage_names)
    }

    fn new_group_id(&self) -> String {
        let stamp = operation_stamp();
        let mut id = format!("group-{stamp}");
        let mut suffix = 1;
        while self.registry.groups.iter().any(|group| group.id == id) {
            id = format!("group-{stamp}-{suffix}");
            suffix += 1;
        }
        id
    }

    /// Set a Kitter-only display description; blank input restores SKILL.md's description.
    pub fn set_description(&mut self, selector: &str, description: &str) -> Result<()> {
        let skill = self.resolve_skill(selector)?;
        self.set_description_by_storage(&skill.record.storage_name, description)
    }

    pub fn set_description_by_storage(
        &mut self,
        storage_name: &str,
        description: &str,
    ) -> Result<()> {
        let mut record = self.resolve_skill(&format!("id:{storage_name}"))?.record;
        record.custom_description = match description.trim() {
            "" => None,
            text => Some(text.to_string()),
        };
        let previous = self
            .registry
            .skills
            .insert(storage_name.to_string(), record);
        if let Err(error) = self.save() {
            if let Some(previous) = previous {
                self.registry
                    .skills
                    .insert(storage_name.to_string(), previous);
            } else {
                self.registry.skills.remove(storage_name);
            }
            return Err(error);
        }
        Ok(())
    }

    pub fn record(&self, name: &str) -> Result<SkillRecord> {
        Ok(self.resolve_skill(name)?.record)
    }

    pub fn record_by_storage(&self, storage_name: &str) -> Result<SkillRecord> {
        validate_name(storage_name)?;
        if let Some(record) = self.registry.skills.get(storage_name) {
            return Ok(record.clone());
        }
        self.list()?
            .into_iter()
            .find(|skill| skill.record.storage_name == storage_name)
            .map(|skill| skill.record)
            .context(crate::user_error!("errors.skill_missing"))
    }

    pub fn set_update_available(&mut self, name: &str, available: bool) -> Result<()> {
        let record = self.record(name)?;
        self.set_update_available_by_storage(&record.storage_name, available)
    }

    pub fn set_update_available_by_storage(
        &mut self,
        storage_name: &str,
        available: bool,
    ) -> Result<()> {
        let record = self
            .registry
            .skills
            .get_mut(storage_name)
            .context(crate::user_error!("errors.skill_missing"))?;
        record.update_available = available;
        self.save()
    }

    pub fn assign_group_by_storage(
        &mut self,
        storage_name: &str,
        group_id: Option<&str>,
    ) -> Result<()> {
        if self
            .registry
            .skills
            .get(storage_name)
            .is_some_and(|record| record.origin.is_builtin())
        {
            crate::user_bail!("errors.builtin_position_fixed");
        }
        if let Some(group_id) = group_id
            && !self
                .registry
                .groups
                .iter()
                .any(|group| group.id == group_id)
        {
            crate::user_bail!("errors.group_missing");
        }
        let record = self
            .registry
            .skills
            .get_mut(storage_name)
            .context(crate::user_error!("errors.skill_missing"))?;
        record.group_id = group_id.map(str::to_string);
        record.last_operated_at = operation_stamp();
        self.save()
    }

    fn storage_name_for(&self, name: &str, identity: &str) -> String {
        let direct = self.config.library_dir.join(name);
        if !direct.exists() && !self.registry.skills.contains_key(name) {
            return name.to_string();
        }
        let mut hasher = std::collections::hash_map::DefaultHasher::new();
        identity.hash(&mut hasher);
        let suffix = format!("{:08x}", hasher.finish() as u32);
        let base = format!("{name}--{suffix}");
        let mut candidate = base.clone();
        let mut index = 2;
        while self.config.library_dir.join(&candidate).exists()
            || self.registry.skills.contains_key(&candidate)
        {
            candidate = format!("{base}-{index}");
            index += 1;
        }
        candidate
    }
}

fn ensure_builtin_skill(library_dir: &Path) -> Result<()> {
    let root = library_dir.join(KITTER_SKILL_STORAGE);
    let agents = root.join("agents");
    let references = root.join("references");
    fs::create_dir_all(&agents)?;
    fs::create_dir_all(&references)?;
    write_builtin_file(&root.join("SKILL.md"), KITTER_SKILL_MD)?;
    write_builtin_file(&agents.join("openai.yaml"), KITTER_OPENAI_YAML)?;
    write_builtin_file(&references.join("install-cli.md"), KITTER_INSTALL_CLI_MD)?;
    write_builtin_file(
        &references.join("agent-plugins.md"),
        KITTER_AGENT_PLUGINS_MD,
    )?;
    write_builtin_file(&references.join("themes.md"), KITTER_THEMES_MD)?;
    Ok(())
}

fn write_builtin_file(path: &Path, content: &str) -> Result<()> {
    if fs::read_to_string(path).ok().as_deref() != Some(content) {
        fs::write(path, content)?;
    }
    Ok(())
}

fn operation_stamp() -> u64 {
    SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map(|duration| duration.as_millis() as u64)
        .unwrap_or_default()
}

fn normalize_group_name(name: &str) -> Result<String> {
    let name = name.trim();
    if name.is_empty() {
        crate::user_bail!("errors.group_name_required");
    }
    Ok(name.to_string())
}

fn unique_group_name(name: &str, used_names: &mut HashSet<String>) -> String {
    let base = name.to_string();
    let mut candidate = base.clone();
    let mut suffix = 2;
    while used_names
        .iter()
        .any(|existing| existing.eq_ignore_ascii_case(&candidate))
    {
        candidate = format!("{base} {suffix}");
        suffix += 1;
    }
    used_names.insert(candidate.clone());
    candidate
}

fn migrated_group_id(source_key: &str, groups: &[SkillGroup]) -> String {
    let mut hasher = std::collections::hash_map::DefaultHasher::new();
    source_key.hash(&mut hasher);
    let base = format!("source-{:08x}", hasher.finish() as u32);
    let mut candidate = base.clone();
    let mut suffix = 2;
    while groups.iter().any(|group| group.id == candidate) {
        candidate = format!("{base}-{suffix}");
        suffix += 1;
    }
    candidate
}

pub fn read_frontmatter(path: &Path) -> Result<(Option<String>, Option<String>)> {
    let (name, description, _) = read_frontmatter_details(path)?;
    Ok((name, description))
}

fn read_frontmatter_details(
    path: &Path,
) -> Result<(Option<String>, Option<String>, Option<String>)> {
    let content = fs::read_to_string(path)?;
    let mut lines = content.lines();
    if lines.next().is_some_and(|line| line.trim() == "---") {
        let frontmatter = lines
            .take_while(|line| line.trim() != "---")
            .collect::<Vec<_>>();
        if let Ok(metadata) = serde_yaml::from_str::<Frontmatter>(&frontmatter.join("\n")) {
            let version = metadata
                .metadata
                .as_ref()
                .and_then(|value| value.get("version"))
                .and_then(|value| match value {
                    serde_yaml::Value::String(value) => Some(value.trim().to_owned()),
                    serde_yaml::Value::Number(value) => Some(value.to_string()),
                    _ => None,
                })
                .filter(|value| !value.is_empty());
            return Ok((
                metadata.name,
                metadata.description.map(trim_description),
                version,
            ));
        }
        let mut name = None;
        let mut description = None;
        for line in frontmatter {
            if let Some(value) = line.strip_prefix("name:") {
                name = Some(unquote(value));
            }
            if let Some(value) = line.strip_prefix("description:") {
                description = Some(unquote(value));
            }
        }
        return Ok((name, description, None));
    }
    Ok((None, None, None))
}

#[derive(Default, Deserialize)]
struct Frontmatter {
    metadata: Option<serde_yaml::Value>,
    name: Option<String>,
    description: Option<String>,
}

fn trim_description(description: String) -> String {
    description.trim_end().to_string()
}

fn unquote(value: &str) -> String {
    value.trim().trim_matches(['\'', '"']).to_string()
}

pub fn validate_name(name: &str) -> Result<()> {
    if name.is_empty() || name.contains('/') || name.contains('\\') || name == "." || name == ".." {
        crate::user_bail!("errors.skill_name_invalid");
    }
    Ok(())
}

pub(crate) fn copy_tree(source: &Path, destination: &Path) -> Result<()> {
    for entry in WalkDir::new(source).follow_links(false) {
        let entry = entry?;
        let relative = entry.path().strip_prefix(source)?;
        if relative
            .components()
            .next()
            .is_some_and(|part| part.as_os_str() == ".git")
        {
            continue;
        }
        let target = destination.join(relative);
        if entry.file_type().is_dir() {
            fs::create_dir_all(&target)?;
        } else if entry.file_type().is_file() {
            if let Some(parent) = target.parent() {
                fs::create_dir_all(parent)?;
            }
            fs::copy(entry.path(), target)?;
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn declared_skill_versions_are_optional_and_do_not_require_semver() {
        let temp = tempfile::tempdir().unwrap();
        let file = temp.path().join("SKILL.md");
        for (metadata, expected) in [
            ("metadata:\n  version: \"1.2.0\"", Some("1.2.0")),
            (
                "metadata:\n  version: \"2026-10-preview\"",
                Some("2026-10-preview"),
            ),
            ("metadata:\n  version: \"   \"", None),
            ("metadata:\n  version: [1, 2]", None),
            ("version: \"1.2.0\"", None),
            ("", None),
        ] {
            fs::write(
                &file,
                format!("---\nname: demo\ndescription: Test\n{metadata}\n---\n"),
            )
            .unwrap();
            assert_eq!(
                read_frontmatter_details(&file).unwrap().2.as_deref(),
                expected
            );
        }
    }

    #[test]
    fn installation_counts_keep_old_projects_and_count_each_project_once() {
        let temp = tempfile::tempdir().unwrap();
        let source = temp.path().join("source");
        fixture_skill(&source, "demo");
        let mut library = SkillLibrary::open_in(temp.path().join("data")).unwrap();
        for index in 0..12 {
            let project = temp.path().join(format!("project-{index}"));
            fs::create_dir_all(&project).unwrap();
            crate::project::install_from_path(
                &project,
                &source,
                "demo",
                &[
                    crate::InstallTarget::universal(),
                    crate::InstallTarget::from("codex"),
                ],
            )
            .unwrap();
            library.config.remember_project(project);
        }
        assert_eq!(library.install_count("demo", &source), 12);
        library.config.save_to(&library.data_dir()).unwrap();
        let mut restored = SkillLibrary::open_in(library.data_dir()).unwrap();
        assert_eq!(restored.install_count("demo", &source), 12);
        restored
            .config
            .touch_project(&restored.config.recent_projects[0].clone());
        assert_eq!(restored.install_count("demo", &source), 12);
    }

    #[test]
    fn update_results_preserve_concurrent_library_changes() {
        let temp = tempfile::tempdir().unwrap();
        let source = temp.path().join("source");
        fixture_skill(&source, "demo");
        let mut library = SkillLibrary::open_in(temp.path().join("data")).unwrap();
        library
            .import(
                &source,
                SkillRecord {
                    name: "demo".into(),
                    storage_name: String::new(),
                    description: String::new(),
                    custom_description: None,
                    origin: SkillOrigin::Unknown,
                    update_available: false,
                    group_id: None,
                    last_operated_at: 1,
                },
            )
            .unwrap();
        let checked = library.record("demo").unwrap();
        let mut concurrent = SkillLibrary::open_in(library.data_dir()).unwrap();
        let group = concurrent.ensure_group("New group").unwrap();
        concurrent.assign_group("demo", Some(&group)).unwrap();
        library
            .apply_update_results(&[(checked.clone(), true)])
            .unwrap();
        assert_eq!(library.record("demo").unwrap().group_id, Some(group));
        // Simulate an installation completed after the check took its snapshot.
        let mut replaced = library.record("demo").unwrap();
        replaced.update_available = false;
        library
            .replace_by_storage(&source, checked.storage_name.clone(), replaced)
            .unwrap();
        assert_eq!(library.apply_update_results(&[(checked, true)]).unwrap(), 0);
        assert!(!library.record("demo").unwrap().update_available);
    }

    #[test]
    fn builtin_skill_is_manual_pinned_and_protected() {
        let temp = tempfile::tempdir().unwrap();
        let data_dir = temp.path().join("data");
        let library_dir = data_dir.join("skills");
        fs::create_dir_all(&library_dir).unwrap();
        fixture_skill(&library_dir.join("another-skill"), "another-skill");
        ensure_builtin_skill(&library_dir).unwrap();

        let builtin_path = library_dir.join(KITTER_SKILL_STORAGE);
        assert!(crate::effective_skills::is_manual_skill(&builtin_path));
        let skill_markdown = fs::read_to_string(builtin_path.join("SKILL.md")).unwrap();
        assert!(skill_markdown.contains("kitter install"));
        assert!(skill_markdown.contains("Get-Command kitter"));
        assert!(skill_markdown.contains("disable-model-invocation: true"));
        assert!(skill_markdown.contains("autoinvoke: false"));
        assert!(
            fs::read_to_string(builtin_path.join("references/install-cli.md"))
                .unwrap()
                .contains("gh release download")
        );
        assert!(
            fs::read_to_string(builtin_path.join("references/agent-plugins.md"))
                .unwrap()
                .contains("kitter agents check")
        );
        assert!(
            fs::read_to_string(builtin_path.join("references/themes.md"))
                .unwrap()
                .contains("kitter theme check")
        );
        assert!(
            fs::read_to_string(builtin_path.join("agents/openai.yaml"))
                .unwrap()
                .contains("allow_implicit_invocation: false")
        );

        assert!(!builtin_path.join("bin").exists());

        let mut registry = Registry::default();
        registry.skills.insert(
            KITTER_SKILL_STORAGE.to_string(),
            SkillRecord {
                name: KITTER_SKILL_NAME.to_string(),
                storage_name: KITTER_SKILL_STORAGE.to_string(),
                description: String::new(),
                custom_description: None,
                origin: SkillOrigin::Builtin,
                update_available: false,
                group_id: None,
                last_operated_at: u64::MAX,
            },
        );
        let mut library = SkillLibrary {
            config: AppConfig {
                library_dir,
                ..AppConfig::default()
            },
            registry,
            data_dir,
        };
        let skills = library.list().unwrap();
        assert_eq!(skills[0].record.name, KITTER_SKILL_NAME);
        assert!(skills[0].record.origin.is_builtin());
        assert!(library.remove_by_storage(KITTER_SKILL_STORAGE).is_err());
        assert!(
            library
                .assign_group_by_storage(KITTER_SKILL_STORAGE, None)
                .is_err()
        );
    }

    #[cfg(target_os = "windows")]
    #[test]
    fn opening_library_does_not_touch_a_locked_legacy_cli() {
        use std::{fs::OpenOptions, io::Read as _, os::windows::fs::OpenOptionsExt as _};

        let temp = tempfile::tempdir().unwrap();
        let data_dir = temp.path().join("data");
        let legacy_cli = data_dir
            .join("skills")
            .join(KITTER_SKILL_STORAGE)
            .join("bin/kitter.exe");
        fs::create_dir_all(legacy_cli.parent().unwrap()).unwrap();
        fs::write(&legacy_cli, b"legacy desktop-hosted CLI").unwrap();
        let mut locked = OpenOptions::new()
            .read(true)
            .share_mode(0)
            .open(&legacy_cli)
            .unwrap();

        let library = SkillLibrary::open_in(&data_dir).unwrap();

        assert_eq!(library.data_dir(), data_dir);
        let mut contents = Vec::new();
        locked.read_to_end(&mut contents).unwrap();
        assert_eq!(contents, b"legacy desktop-hosted CLI");
    }

    #[cfg(unix)]
    fn adoption_fixture() -> (tempfile::TempDir, SkillLibrary, PathBuf) {
        let temp = tempfile::tempdir().unwrap();
        let root = temp.path().canonicalize().unwrap();
        let home = root.join("home");
        let library_dir = root.join("data/skills");
        fs::create_dir_all(&home).unwrap();
        fs::create_dir_all(&library_dir).unwrap();
        let library = SkillLibrary {
            config: AppConfig {
                library_dir,
                ..AppConfig::default()
            },
            registry: Registry::default(),
            data_dir: root.join("data"),
        };
        (temp, library, home)
    }

    fn fixture_skill(path: &Path, name: &str) {
        fs::create_dir_all(path).unwrap();
        fs::write(
            path.join("SKILL.md"),
            format!("---\nname: {name}\ndescription: test\n---\n"),
        )
        .unwrap();
        fs::write(path.join("keep.txt"), "original source").unwrap();
    }

    #[cfg(unix)]
    fn discover(library: &SkillLibrary, home: &Path) -> crate::adoption::AdoptionScan {
        crate::adoption::scan(
            home,
            &[],
            &library.config.library_dir,
            &library.list().unwrap(),
            &std::sync::atomic::AtomicBool::new(false),
        )
        .unwrap()
    }

    #[cfg(unix)]
    #[test]
    fn adoption_links_library_and_all_references_without_copying_or_deleting_source() {
        use std::os::unix::fs::symlink;
        let (_temp, mut library, home) = adoption_fixture();
        let source = home.join("source");
        fixture_skill(&source, "demo");
        fs::create_dir_all(home.join(".claude/skills")).unwrap();
        let link = home.join(".claude/skills/demo");
        symlink("../../source", &link).unwrap();
        symlink(&source, home.join("custom-alias")).unwrap();
        let scan = discover(&library, &home);
        let candidate = &scan.candidates[0];
        let storage = library
            .adopt(candidate, &scan.references_for(candidate))
            .unwrap();
        assert!(library.is_linked_source(&storage));
        assert!(crate::source::update_by_storage(&mut library, &storage).is_err());
        assert_eq!(fs::read_link(&link).unwrap(), source);
        assert_eq!(
            crate::project::list(&home, &library.config.library_dir).unwrap()[0].installations[0]
                .managed,
            true
        );
        let scan = discover(&library, &home);
        library
            .adopt(
                &scan.candidates[0],
                &scan.references_for(&scan.candidates[0]),
            )
            .unwrap();
        assert_eq!(library.list().unwrap().len(), 1);
        library.remove_by_storage(&storage).unwrap();
        assert_eq!(
            fs::read_to_string(source.join("keep.txt")).unwrap(),
            "original source"
        );
        assert!(link.symlink_metadata().is_err());
        assert_eq!(home.join("custom-alias").canonicalize().unwrap(), source); // Outside direct install roots.
    }

    #[cfg(unix)]
    #[test]
    fn adoption_rolls_back_links_and_registration_when_save_fails() {
        use std::os::unix::fs::symlink;
        let (_temp, mut library, home) = adoption_fixture();
        fixture_skill(&home.join("source"), "demo");
        fs::create_dir_all(home.join(".claude/skills")).unwrap();
        symlink("../../source", home.join(".claude/skills/alias")).unwrap();
        let scan = discover(&library, &home);
        library.data_dir = home.join("source/SKILL.md");
        assert!(
            library
                .adopt(
                    &scan.candidates[0],
                    &scan.references_for(&scan.candidates[0])
                )
                .is_err()
        );
        assert_eq!(
            home.join(".claude/skills/alias").canonicalize().unwrap(),
            home.join("source")
        );
        assert!(library.list().unwrap().is_empty());
        assert!(library.registry.skills.is_empty());
        assert!(home.join("source/keep.txt").is_file());
    }

    #[cfg(unix)]
    #[test]
    fn adopted_same_names_keep_distinct_source_identities_and_storage() {
        let (_temp, mut library, home) = adoption_fixture();
        fixture_skill(&home.join(".agents/skills/a"), "same");
        fixture_skill(&home.join(".agents/skills/b"), "same");
        let scan = discover(&library, &home);
        for candidate in &scan.candidates {
            library.adopt(candidate, &[]).unwrap();
        }
        let skills = library.list().unwrap();
        assert_eq!(skills.len(), 2);
        assert_ne!(
            skills[0].record.identity_key(),
            skills[1].record.identity_key()
        );
        assert_ne!(skills[0].record.storage_name, skills[1].record.storage_name);
        assert!(library.resolve_skill("same").is_err());
        for skill in skills {
            let resolved = library
                .resolve_skill(&format!("id:{}", skill.record.storage_name))
                .unwrap();
            assert_eq!(resolved.path, skill.path);
        }
    }

    #[cfg(unix)]
    #[test]
    fn switching_an_identity_updates_chained_and_library_references() {
        use std::os::unix::fs::symlink;
        for fail_save in [false, true] {
            let (_temp, mut library, home) = adoption_fixture();
            for project in ["a", "b"] {
                let root = home.join(project);
                fixture_skill(&root.join(".agents/skills/alias"), "demo");
                fs::write(
                    root.join("skills-lock.json"),
                    r#"{"skills":{"alias":{"source":"owner/repo","sourceType":"github"}}}"#,
                )
                .unwrap();
            }
            let a = home.join("a/.agents/skills/alias");
            let b = home.join("b/.agents/skills/alias");
            let scan = discover(&library, &home);
            let first = scan.candidates.iter().find(|c| c.source == a).unwrap();
            let storage = library.adopt(first, &[]).unwrap();
            let library_path = library.config.library_dir.join(&storage);
            fs::create_dir_all(home.join(".codex/skills")).unwrap();
            symlink(&library_path, home.join(".codex/skills/library-ref")).unwrap();
            symlink(&a, home.join(".codex/skills/first-ref")).unwrap();
            symlink(
                home.join(".codex/skills/first-ref"),
                home.join(".codex/skills/chained-ref"),
            )
            .unwrap();
            let scan = discover(&library, &home);
            let second = scan.candidates.iter().find(|c| c.source == b).unwrap();
            assert_eq!(scan.references_for(second).len(), 5);
            if fail_save {
                library.data_dir = home.join("a/.agents/skills/alias/SKILL.md");
            }
            let result = library.adopt(second, &scan.references_for(second));
            assert_eq!(result.is_err(), fail_save);
            let expected = if fail_save { &a } else { &b };
            for reference in ["library-ref", "first-ref", "chained-ref"] {
                assert_eq!(
                    &home
                        .join(".codex/skills")
                        .join(reference)
                        .canonicalize()
                        .unwrap(),
                    expected
                );
            }
            assert_eq!(&library_path.canonicalize().unwrap(), expected);
            assert!(a.join("keep.txt").is_file());
            assert!(b.join("keep.txt").is_file());
            assert_eq!(library.list().unwrap().len(), 1);
        }
    }

    #[cfg(unix)]
    #[test]
    fn removal_does_not_delete_a_repointed_reference_or_a_direct_source_directory() {
        use std::os::unix::fs::symlink;
        let (_temp, mut library, home) = adoption_fixture();
        let source = home.join(".agents/skills/demo");
        fixture_skill(&source, "demo");
        fixture_skill(&home.join("other"), "other");
        fs::create_dir_all(home.join(".claude/skills")).unwrap();
        symlink(&source, home.join(".claude/skills/alias")).unwrap();
        let scan = discover(&library, &home);
        let candidate = scan.candidates.iter().find(|c| c.name == "demo").unwrap();
        let storage = library
            .adopt(candidate, &scan.references_for(candidate))
            .unwrap();
        assert!(
            !crate::project::list(&home, &library.config.library_dir).unwrap()[0].installations[0]
                .managed
        );
        crate::adoption::replace_link(&home.join(".claude/skills/alias"), &home.join("other"))
            .unwrap();
        library.remove_by_storage(&storage).unwrap();
        assert!(source.join("keep.txt").is_file());
        assert_eq!(
            home.join(".claude/skills/alias").canonicalize().unwrap(),
            home.join("other")
        );
    }

    #[cfg(unix)]
    #[test]
    fn direct_install_scan_does_not_adopt_or_modify_plugins() {
        let (_temp, library, home) = adoption_fixture();
        let root = home.join(".claude/plugins/cache/market/demo/v1");
        fixture_skill(&root.join("skills/demo"), "demo");
        let registry_path = home.join(".claude/plugins/installed_plugins.json");
        let bytes = serde_json::to_vec(
            &serde_json::json!({"plugins":{"demo@market":[{"scope":"user","installPath":root}]}}),
        )
        .unwrap();
        fs::write(&registry_path, &bytes).unwrap();
        let scan = discover(&library, &home);
        assert!(scan.candidates.is_empty());
        assert_eq!(fs::read(registry_path).unwrap(), bytes);
        assert!(root.join("skills/demo/keep.txt").is_file());
    }

    #[test]
    fn reads_literal_block_descriptions() {
        let temp = tempfile::tempdir().unwrap();
        let path = temp.path().join("SKILL.md");
        fs::write(
            &path,
            "---\nname: multiline\ndescription: |\n  First line\n  Second line\n---\n",
        )
        .unwrap();

        assert_eq!(
            read_frontmatter(&path).unwrap(),
            (
                Some("multiline".into()),
                Some("First line\nSecond line".into())
            )
        );
    }

    #[test]
    fn list_reads_the_current_description_without_persisting_it() {
        let temp = tempfile::tempdir().unwrap();
        let library_dir = temp.path().join("skills");
        let skill_dir = library_dir.join("demo");
        fs::create_dir_all(&skill_dir).unwrap();
        let skill_file = skill_dir.join("SKILL.md");
        fs::write(&skill_file, "---\nname: demo\ndescription: first\n---\n").unwrap();

        let library = SkillLibrary {
            config: AppConfig {
                library_dir,
                ..AppConfig::default()
            },
            registry: Registry::default(),
            data_dir: temp.path().join("data"),
        };

        assert_eq!(library.list().unwrap()[0].record.description, "first");
        fs::write(&skill_file, "---\nname: demo\ndescription: second\n---\n").unwrap();
        assert_eq!(library.list().unwrap()[0].record.description, "second");

        let json = serde_json::to_string(&library.list().unwrap()[0].record).unwrap();
        assert!(!json.contains("description"));
    }

    #[test]
    fn group_order_is_persisted_without_changing_group_identity() {
        let temp = tempfile::tempdir().unwrap();
        let mut library = SkillLibrary::open_in(temp.path()).unwrap();
        let a = library.create_group("A").unwrap();
        let b = library.create_group("B").unwrap();
        let c = library.create_group("C").unwrap();
        assert!(library.move_group(&a.id, &c.id, true).unwrap());
        assert_eq!(
            library
                .groups()
                .iter()
                .map(|g| g.name.as_str())
                .collect::<Vec<_>>(),
            ["B", "C", "A"]
        );
        assert!(library.move_group(&a.id, &b.id, false).unwrap());
        assert!(!library.move_group(&a.id, &b.id, false).unwrap());
        assert!(!library.move_group(&a.id, &a.id, true).unwrap());
        assert!(!library.move_group("missing", &a.id, true).unwrap());
        let reopened = SkillLibrary::open_in(temp.path()).unwrap();
        assert_eq!(
            reopened
                .groups()
                .iter()
                .map(|g| g.id.clone())
                .collect::<Vec<_>>(),
            [a.id, b.id, c.id]
        );
    }

    #[test]
    fn group_names_preserve_source_style_separators() {
        let temp = tempfile::tempdir().unwrap();
        let data_dir = temp.path().join("data");
        let mut library = SkillLibrary::open_in(&data_dir).unwrap();

        let group = library.create_group("owner/repository").unwrap();
        assert_eq!(group.name, "owner/repository");
        library.rename_group(&group.id, r"team\skills").unwrap();

        let reopened = SkillLibrary::open_in(data_dir).unwrap();
        assert_eq!(reopened.groups()[0].name, r"team\skills");
    }

    #[test]
    fn local_import_links_source_and_removal_keeps_source() {
        let temp = tempfile::tempdir().unwrap();
        let source = temp.path().join("source");
        fixture_skill(&source, "demo");
        let mut library = SkillLibrary::open_in(temp.path().join("data")).unwrap();
        let group = library.create_group("local").unwrap();
        library
            .import(
                &source,
                SkillRecord {
                    name: "demo".into(),
                    storage_name: String::new(),
                    description: String::new(),
                    custom_description: None,
                    origin: SkillOrigin::Local {
                        path: source.clone(),
                        source_root: None,
                        install_mode: crate::LocalInstallMode::Link,
                        source_hash: None,
                    },
                    update_available: false,
                    group_id: Some(group.id.clone()),
                    last_operated_at: 0,
                },
            )
            .unwrap();
        let record = library.record("demo").unwrap();
        let path = library.skill_path_by_storage(&record.storage_name).unwrap();
        assert!(library.is_linked_source(&record.storage_name));
        assert_eq!(path.canonicalize().unwrap(), source.canonicalize().unwrap());
        fs::write(source.join("body.txt"), "changed").unwrap();
        assert_eq!(
            fs::read_to_string(path.join("body.txt")).unwrap(),
            "changed"
        );
        assert_eq!(crate::source::check_updates(&mut library).unwrap(), 0);
        let mut reopened = SkillLibrary::open_in(temp.path().join("data")).unwrap();
        assert_eq!(reopened.record("demo").unwrap().group_id, Some(group.id));
        reopened.remove_by_storage(&record.storage_name).unwrap();
        assert!(source.join("SKILL.md").is_file());
        assert!(path.symlink_metadata().is_err());
    }

    #[test]
    fn updating_legacy_local_copy_links_source_and_keeps_backup() {
        let temp = tempfile::tempdir().unwrap();
        let source = temp.path().join("source");
        fixture_skill(&source, "demo");
        let mut library = SkillLibrary::open_in(temp.path().join("data")).unwrap();
        let group = library.create_group("local").unwrap();
        // Reproduce the copy and registry written by earlier versions.
        library
            .import(
                &source,
                SkillRecord {
                    name: "demo".into(),
                    storage_name: String::new(),
                    description: String::new(),
                    custom_description: None,
                    origin: SkillOrigin::Unknown,
                    update_available: false,
                    group_id: Some(group.id.clone()),
                    last_operated_at: 0,
                },
            )
            .unwrap();
        library.registry.skills.get_mut("demo").unwrap().origin = SkillOrigin::Local {
            path: source.clone(),
            source_root: None,
            install_mode: crate::LocalInstallMode::Link,
            source_hash: None,
        };
        library.save().unwrap();
        let installed = library.skill_path_by_storage("demo").unwrap();
        fs::write(installed.join("local-edit.txt"), "keep me").unwrap();
        crate::source::update_by_storage(&mut library, "demo").unwrap();
        assert!(library.is_linked_source("demo"));
        assert_eq!(
            installed.canonicalize().unwrap(),
            source.canonicalize().unwrap()
        );
        assert_eq!(library.record("demo").unwrap().group_id, Some(group.id));
        let backup = library.registry.adopted_sources["demo"]
            .previous_library
            .as_ref()
            .unwrap();
        assert_eq!(
            fs::read_to_string(backup.join("local-edit.txt")).unwrap(),
            "keep me"
        );
        assert!(!source.join("local-edit.txt").exists());
    }

    #[test]
    fn restoring_missing_skills_reapplies_trigger_modes_and_refreshes_originals() {
        for mode in [TriggerMode::Manual, TriggerMode::Automatic] {
            let temp = tempfile::tempdir().unwrap();
            let source = temp.path().join("source");
            fixture_skill(&source, "demo");
            let mut library = SkillLibrary::open_in(temp.path().join("data")).unwrap();
            library
                .import(
                    &source,
                    SkillRecord {
                        name: "demo".into(),
                        storage_name: String::new(),
                        description: String::new(),
                        custom_description: None,
                        origin: SkillOrigin::Unknown,
                        update_available: false,
                        group_id: None,
                        last_operated_at: 0,
                    },
                )
                .unwrap();
            library.set_trigger_mode_by_storage("demo", mode).unwrap();
            let installed = library.skill_path_by_storage("demo").unwrap();
            let record = library.record_by_storage("demo").unwrap();
            fs::remove_dir_all(&installed).unwrap();
            // The source can change while the library files are missing.
            fs::write(source.join("SKILL.md"), "---\nname: demo\ndescription: Restored\ndisable-model-invocation: true\n---\nNew instructions\n").unwrap();
            let original = TriggerSource::read(&source).unwrap();
            library.import(&source, record).unwrap();
            let mut library = SkillLibrary::open_in(library.data_dir()).unwrap();
            assert_eq!(library.trigger_mode_by_storage("demo"), mode);
            assert_eq!(
                TriggerSource::read(&installed).unwrap(),
                original.render(mode).unwrap()
            );
            library
                .set_trigger_mode_by_storage("demo", TriggerMode::FollowSkill)
                .unwrap();
            assert_eq!(TriggerSource::read(&installed).unwrap(), original);
        }
    }

    #[test]
    fn trigger_override_survives_updates_and_follow_restores_the_new_source() {
        let temp = tempfile::tempdir().unwrap();
        let data_dir = temp.path().join("data");
        let source = temp.path().join("source");
        fixture_skill(&source, "demo");
        fs::create_dir_all(source.join("agents")).unwrap();
        fs::write(
            source.join("agents/openai.yaml"),
            "interface:\n  display_name: Original\n",
        )
        .unwrap();
        let mut library = SkillLibrary::open_in(&data_dir).unwrap();
        library
            .import(
                &source,
                SkillRecord {
                    name: "demo".into(),
                    storage_name: String::new(),
                    description: String::new(),
                    custom_description: None,
                    origin: SkillOrigin::Unknown,
                    update_available: false,
                    group_id: None,
                    last_operated_at: 0,
                },
            )
            .unwrap();

        library
            .set_trigger_mode_by_storage("demo", TriggerMode::Manual)
            .unwrap();
        let installed = library.skill_path_by_storage("demo").unwrap();
        assert!(
            fs::read_to_string(installed.join("SKILL.md"))
                .unwrap()
                .contains("disable-model-invocation: true")
        );
        assert!(
            fs::read_to_string(installed.join("agents/openai.yaml"))
                .unwrap()
                .contains("allow_implicit_invocation: false")
        );

        let updated_skill = "---\nname: demo\ndescription: updated\n---\nUpdated body\n";
        let updated_openai = "interface:\n  display_name: Updated\n";
        fs::write(source.join("SKILL.md"), updated_skill).unwrap();
        fs::write(source.join("agents/openai.yaml"), updated_openai).unwrap();
        let record = library.record_by_storage("demo").unwrap();
        library
            .replace_by_storage(&source, "demo".into(), record)
            .unwrap();
        assert!(
            fs::read_to_string(installed.join("SKILL.md"))
                .unwrap()
                .contains("disable-model-invocation: true")
        );

        library
            .set_trigger_mode_by_storage("demo", TriggerMode::FollowSkill)
            .unwrap();
        assert_eq!(
            fs::read_to_string(installed.join("SKILL.md")).unwrap(),
            updated_skill
        );
        assert_eq!(
            fs::read_to_string(installed.join("agents/openai.yaml")).unwrap(),
            updated_openai
        );
    }
}
