//! Agent-specific discovery and context-cost estimation for effective skills.
//!
//! The public interface returns an initial-context snapshot. Agent adapters own
//! static discovery profiles; scanner and catalog modules are internal primitives.

use std::{
    collections::{HashMap, HashSet},
    env, fs,
    path::{Path, PathBuf},
};

use serde::{Deserialize, Serialize};

mod adapters;
#[cfg(test)]
mod additional_agents;
#[allow(dead_code)] // Used when plugin dispatch is connected after the registry migration.
mod engine;
#[cfg(test)]
mod golden;
#[cfg(test)]
mod plugin_tests_t5a;
#[cfg(test)]
mod plugin_tests_t5b;
#[cfg(test)]
mod plugin_tests_t5c;
mod scanner;

pub use crate::agent_plugins::AgentId;
#[cfg(test)]
use crate::agent_plugins::AgentRegistry;

#[derive(Clone, Copy, Debug, Default)]
pub enum SkillView {
    #[default]
    All,
    Skills,
    Plugins,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum SkillVisibility {
    Automatic,
    NameOnly,
    ManualOnly,
    Conditional,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum SkillScope {
    Local,
    Repository,
    User,
    System,
}

/// Provenance for an effective Skill or a discovery root.
///
/// This is intentionally separate from [`SkillScope`]. A plugin can be
/// installed in a user or system scope while still needing its own UI group.
///
/// Plugin identity is the stable provider identity (for example
/// `deploy@official`), while `display_name` is the human-facing name read
/// from the provider manifest or derived from that identity.
#[derive(Clone, Debug, PartialEq, Eq, Serialize)]
#[serde(tag = "type", rename_all = "snake_case")]
pub enum SkillSource {
    Filesystem,
    Builtin,
    Plugin { id: String, display_name: String },
}

impl SkillSource {
    pub fn is_plugin(&self) -> bool {
        matches!(self, Self::Plugin { .. })
    }

    pub fn plugin_id(&self) -> Option<&str> {
        match self {
            Self::Plugin { id, .. } => Some(id),
            _ => None,
        }
    }

    pub fn plugin_display_name(&self) -> Option<&str> {
        match self {
            Self::Plugin { display_name, .. } => Some(display_name),
            _ => None,
        }
    }
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize)]
pub struct EffectiveSkill {
    /// Provider registration ID. Most providers use the frontmatter name;
    /// OpenCode V2 derives it from the source path.
    pub id: String,
    pub name: String,
    pub description: String,
    pub when_to_use: Option<String>,
    pub path: PathBuf,
    /// Discovery root that made this Skill effective. The Projects UI uses
    /// this exact value for provenance instead of trying to reconstruct a
    /// provider-specific user/project directory from the Skill file path.
    pub root_path: Option<PathBuf>,
    /// The path string, if this provider actually places one in its model
    /// catalog. This is intentionally not inferred from [`Self::path`].
    pub prompt_path: Option<String>,
    pub scope: SkillScope,
    pub visibility: SkillVisibility,
    pub source: SkillSource,
}

impl EffectiveSkill {
    pub fn is_plugin(&self) -> bool {
        self.source.is_plugin()
    }
}

#[derive(Clone, Debug, PartialEq, Eq, Serialize)]
pub struct AgentContextEstimate {
    pub agent: AgentId,
    pub discovered_count: usize,
    pub model_visible_count: usize,
    pub manual_only_count: usize,
    pub name_only_count: usize,
    pub conditional_count: usize,
    pub estimated_tokens: usize,
    pub skills: Vec<EffectiveSkill>,
}

impl AgentContextEstimate {
    /// Plugin contributions are kept in the same effective set as filesystem
    /// Skills, but this view lets the UI render a plugin-specific tab without
    /// reimplementing source classification.
    pub fn plugin_skills(&self) -> impl Iterator<Item = &EffectiveSkill> {
        self.skills.iter().filter(|skill| skill.is_plugin())
    }
}

pub struct EffectiveSkillGroup<'a> {
    entries: Vec<(AgentId, &'a EffectiveSkill)>,
}

impl<'a> EffectiveSkillGroup<'a> {
    pub fn name(&self) -> &str {
        &self.entries[0].1.name
    }

    pub fn entries(&self) -> &[(AgentId, &'a EffectiveSkill)] {
        &self.entries
    }
}

/// Groups the same logical Skill across Agent snapshots.
///
/// Agents can expose different names for one filesystem entry (for example,
/// Claude's `build_from_zero` and Grok's normalized `build-from-zero`). A
/// matching name or canonical filesystem path joins entries into one group.
pub fn group_effective_skills<'a>(
    entries: impl IntoIterator<Item = (AgentId, &'a EffectiveSkill)>,
) -> Vec<EffectiveSkillGroup<'a>> {
    let mut paths = HashMap::<PathBuf, PathBuf>::new();
    group_effective_skills_with_paths(entries, |path| {
        paths
            .entry(path.to_path_buf())
            .or_insert_with(|| path.canonicalize().unwrap_or_else(|_| path.to_path_buf()))
            .clone()
    })
}

pub(crate) fn group_effective_skills_with_paths<'a>(
    entries: impl IntoIterator<Item = (AgentId, &'a EffectiveSkill)>,
    mut canonical_path: impl FnMut(&Path) -> PathBuf,
) -> Vec<EffectiveSkillGroup<'a>> {
    struct Node<'a> {
        parent: usize,
        children: Vec<usize>,
        entry: (AgentId, &'a EffectiveSkill),
    }

    fn root(nodes: &mut [Node<'_>], mut index: usize) -> usize {
        let start = index;
        while nodes[index].parent != index {
            index = nodes[index].parent;
        }
        let root = index;
        index = start;
        while nodes[index].parent != index {
            let next = nodes[index].parent;
            nodes[index].parent = root;
            index = next;
        }
        root
    }

    let mut logical_ids = HashMap::<(AgentId, String), usize>::new();
    let mut paths = HashMap::<PathBuf, usize>::new();
    let mut nodes = Vec::<Node<'a>>::new();
    for (agent, skill) in entries {
        let path =
            (!matches!(skill.source, SkillSource::Builtin)).then(|| canonical_path(&skill.path));
        let mut matching = Vec::with_capacity(2);
        let logical_id = path.is_none().then(|| (agent.clone(), skill.id.clone()));
        if let Some(&index) = logical_id.as_ref().and_then(|id| logical_ids.get(id)) {
            matching.push(root(&mut nodes, index));
        }
        if let Some(index) = path.as_ref().and_then(|path| paths.get(path)).copied() {
            matching.push(root(&mut nodes, index));
        }
        // Keep repeated sightings in discovery order, without merging different
        // files merely because their display names happen to match.
        matching.sort_unstable();
        matching.dedup();
        let index = nodes.len();
        for &matched in &matching {
            nodes[matched].parent = index;
        }
        nodes.push(Node {
            parent: index,
            children: matching,
            entry: (agent, skill),
        });
        if let Some(id) = logical_id {
            logical_ids.insert(id, index);
        }
        if let Some(path) = path {
            paths.insert(path, index);
        }
    }

    let mut result = Vec::new();
    for (index, node) in nodes.iter().enumerate() {
        if node.parent != index {
            continue;
        }
        // Flatten once instead of copying a growing group on every match.
        let mut entries = Vec::new();
        let mut stack = vec![(index, false)];
        while let Some((index, emit)) = stack.pop() {
            if emit {
                entries.push(nodes[index].entry.clone());
            } else {
                stack.push((index, true));
                stack.extend(
                    nodes[index]
                        .children
                        .iter()
                        .rev()
                        .map(|&child| (child, false)),
                );
            }
        }
        result.push(EffectiveSkillGroup { entries });
    }
    result.sort_by(|left, right| left.name().cmp(right.name()));
    result
}

#[cfg(test)]
mod grouping_regression_tests {
    use super::*;
    fn reference<'a>(
        entries: impl IntoIterator<Item = (AgentId, &'a EffectiveSkill)>,
    ) -> Vec<EffectiveSkillGroup<'a>> {
        struct Candidate<'a> {
            agent: AgentId,
            skill: &'a EffectiveSkill,
            filesystem_path: Option<PathBuf>,
        }

        let mut groups = Vec::<Vec<Candidate<'a>>>::new();
        for (agent, skill) in entries {
            let filesystem_path = (!matches!(skill.source, SkillSource::Builtin)).then(|| {
                skill
                    .path
                    .canonicalize()
                    .unwrap_or_else(|_| skill.path.clone())
            });
            let candidate = Candidate {
                agent,
                skill,
                filesystem_path,
            };
            let matching = groups
                .iter()
                .enumerate()
                .filter_map(|(index, group)| {
                    group
                        .iter()
                        .any(|entry| {
                            (entry.filesystem_path.is_none()
                                && candidate.filesystem_path.is_none()
                                && entry.agent == candidate.agent
                                && entry.skill.id == candidate.skill.id
                                && entry.skill.source == candidate.skill.source)
                                || entry
                                    .filesystem_path
                                    .as_ref()
                                    .zip(candidate.filesystem_path.as_ref())
                                    .is_some_and(|(left, right)| left == right)
                        })
                        .then_some(index)
                })
                .collect::<Vec<_>>();
            if matching.is_empty() {
                groups.push(vec![candidate]);
                continue;
            }

            let mut merged = Vec::new();
            for index in matching.into_iter().rev() {
                let mut group = groups.remove(index);
                group.append(&mut merged);
                merged = group;
            }
            merged.push(candidate);
            groups.push(merged);
        }

        let mut result = groups
            .into_iter()
            .map(|group| EffectiveSkillGroup {
                entries: group
                    .into_iter()
                    .map(|entry| (entry.agent, entry.skill))
                    .collect(),
            })
            .collect::<Vec<_>>();
        result.sort_by(|left, right| left.name().cmp(right.name()));
        result
    }

    #[test]
    fn indexed_grouping_preserves_file_identity_and_entry_order() {
        let temp = tempfile::tempdir().unwrap();
        let files = (0..8)
            .map(|i| {
                let path = temp.path().join(format!("file-{i}"));
                if i % 2 == 0 {
                    fs::write(&path, "fixture").unwrap();
                }
                path
            })
            .collect::<Vec<_>>();
        let mut seed = 17u64;
        for _ in 0..48 {
            let skills = (0..40)
                .map(|i| {
                    seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1);
                    EffectiveSkill {
                        id: i.to_string(),
                        name: format!("name-{}", (seed >> 20) % 9),
                        description: String::new(),
                        when_to_use: None,
                        path: files[((seed >> 30) % 8) as usize].clone(),
                        root_path: None,
                        prompt_path: None,
                        scope: SkillScope::Local,
                        visibility: SkillVisibility::Automatic,
                        source: match seed % 7 {
                            0 => SkillSource::Builtin,
                            1 => SkillSource::Plugin {
                                id: "plugin".into(),
                                display_name: "Plugin".into(),
                            },
                            _ => SkillSource::Filesystem,
                        },
                    }
                })
                .collect::<Vec<_>>();
            let entries = || {
                skills.iter().enumerate().map(|(i, skill)| {
                    (
                        if i % 2 == 0 {
                            AgentId::from("codex")
                        } else {
                            AgentId::from("claude-code")
                        },
                        skill,
                    )
                })
            };
            let signature = |groups: Vec<EffectiveSkillGroup<'_>>| {
                groups
                    .into_iter()
                    .map(|group| {
                        (
                            group.name().to_string(),
                            group
                                .entries()
                                .iter()
                                .map(|(agent, skill)| (agent.clone(), skill.id.clone()))
                                .collect::<Vec<_>>(),
                        )
                    })
                    .collect::<Vec<_>>()
            };
            assert_eq!(
                signature(group_effective_skills(entries())),
                signature(reference(entries()))
            );
        }
    }
}

#[derive(Clone, Debug)]
pub(crate) struct DiscoveryContext {
    pub cwd: PathBuf,
    pub home: PathBuf,
    pub repository_root: Option<PathBuf>,
}

#[derive(Clone, Debug)]
pub(crate) struct SkillRoot {
    pub path: PathBuf,
    pub scope: SkillScope,
    pub include_root_markdown: bool,
    pub flat_markdown_only: bool,
    pub direct_children_only: bool,
    pub follow_directory_symlinks: bool,
    pub exact_skill_file: Option<PathBuf>,
    pub source: SkillSource,
}

impl SkillRoot {
    fn new(path: PathBuf, scope: SkillScope) -> Self {
        Self {
            path,
            scope,
            include_root_markdown: false,
            flat_markdown_only: false,
            direct_children_only: false,
            follow_directory_symlinks: true,
            exact_skill_file: None,
            source: SkillSource::Filesystem,
        }
    }

    fn plugin(
        path: PathBuf,
        scope: SkillScope,
        id: impl Into<String>,
        display_name: impl Into<String>,
    ) -> Self {
        let mut root = Self::new(path, scope);
        root.source = SkillSource::Plugin {
            id: id.into(),
            display_name: display_name.into(),
        };
        root
    }

    fn with_source(mut self, source: SkillSource) -> Self {
        self.source = source;
        self
    }

    fn with_root_markdown(mut self) -> Self {
        self.include_root_markdown = true;
        self
    }

    fn flat_markdown(mut self) -> Self {
        self.include_root_markdown = true;
        self.flat_markdown_only = true;
        self
    }

    fn direct_children(mut self) -> Self {
        self.direct_children_only = true;
        self
    }

    fn without_directory_symlinks(mut self) -> Self {
        self.follow_directory_symlinks = false;
        self
    }

    fn exact(skill_file: PathBuf, scope: SkillScope) -> Self {
        Self {
            path: skill_file
                .parent()
                .map(Path::to_path_buf)
                .unwrap_or_default(),
            scope,
            include_root_markdown: true,
            flat_markdown_only: false,
            direct_children_only: false,
            follow_directory_symlinks: true,
            exact_skill_file: Some(skill_file),
            source: SkillSource::Filesystem,
        }
    }
}

#[derive(Clone, Debug)]
struct SkillMetadata {
    pub name: String,
    pub description: String,
    pub has_explicit_description: bool,
    pub when_to_use: Option<String>,
    pub source_path: PathBuf,
}

/// Potential readers of a destination, before a Skill is installed. This uses
/// the same resolved roots as discovery; Skill validation and overrides still
/// determine availability after installation.
pub fn agents_reading_root(project: &Path, root: &Path) -> Vec<AgentId> {
    let home = crate::user_home().unwrap_or_else(|| project.to_path_buf());
    agents_reading_root_with_home(project, &home, root)
}

fn agents_reading_root_with_home(project: &Path, home: &Path, root: &Path) -> Vec<AgentId> {
    let context = crate::agent_plugins::HostContext {
        cwd: project.to_path_buf(),
        home: home.to_path_buf(),
        repo_root: find_repository_root(project),
        is_global: same_directory(project, home),
    };
    let canonical = |path: &Path| path.canonicalize().unwrap_or_else(|_| path.to_path_buf());
    let root = canonical(root);
    crate::agent_plugins::AgentRegistry::global()
        .agents()
        .iter()
        .filter(|agent| !agent.global_only || context.is_global)
        .filter(|agent| {
            agent.skills.as_ref().is_some_and(|skills| {
                engine::resolve_roots(skills, &agent.source, &context).is_ok_and(|roots| {
                    roots.iter().any(|candidate| {
                        candidate.exact_file.is_none() && canonical(&candidate.path) == root
                    })
                })
            })
        })
        .map(|agent| agent.id.clone())
        .collect()
}

pub fn estimate_project(project: &Path) -> Vec<AgentContextEstimate> {
    estimate_project_view(project, SkillView::All)
}

pub fn estimate_project_view(project: &Path, view: SkillView) -> Vec<AgentContextEstimate> {
    let home = crate::user_home().unwrap_or_else(|| project.to_path_buf());
    let context = DiscoveryContext {
        cwd: project.to_path_buf(),
        home: home.clone(),
        repository_root: find_repository_root(project),
    };
    adapters::inspect_project_view(
        crate::agent_plugins::AgentRegistry::global(),
        &context,
        is_global_context(&context),
        view,
    )
    .0
}

pub fn estimate_project_with_home(project: &Path, home: &Path) -> Vec<AgentContextEstimate> {
    let context = DiscoveryContext {
        cwd: project.to_path_buf(),
        home: home.to_path_buf(),
        repository_root: find_repository_root(project),
    };
    adapters::inspect_project(
        crate::agent_plugins::AgentRegistry::global(),
        &context,
        is_global_context(&context),
    )
    .0
}

pub fn check_project(
    registry: &crate::agent_plugins::AgentRegistry,
    project: &Path,
) -> (
    Vec<AgentContextEstimate>,
    Vec<crate::agent_plugins::PluginDiagnostic>,
) {
    let home = crate::user_home().unwrap_or_else(|| project.to_path_buf());
    let context = DiscoveryContext {
        cwd: project.to_path_buf(),
        home: home.clone(),
        repository_root: find_repository_root(project),
    };
    adapters::inspect_project(registry, &context, is_global_context(&context))
}

#[cfg(test)]
mod plugin_diagnostic_tests {
    use super::*;
    use crate::agent_plugins::{AgentRegistry, BUILTIN_PLUGINS, PluginOrigin};

    #[test]
    fn check_reports_throwing_filter_and_keeps_other_agents() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("broken.js");
        std::fs::write(
            &path,
            r#"export default {
            apiVersion: 1, id: 'broken', name: 'Broken',
            skills: { roots: {}, filter() { throw new Error('filter failed'); } }
        };"#,
        )
        .unwrap();
        let registry = AgentRegistry::load(BUILTIN_PLUGINS, std::slice::from_ref(&path));
        assert!(registry.diagnostics().is_empty());
        let (estimates, diagnostics) = check_project(&registry, dir.path());
        assert!(
            estimates
                .iter()
                .any(|estimate| estimate.agent.as_str() == "codex")
        );
        assert!(
            !estimates
                .iter()
                .any(|estimate| estimate.agent.as_str() == "broken")
        );
        assert_eq!(diagnostics.len(), 1);
        assert_eq!(diagnostics[0].id.as_deref(), Some("broken"));
        assert_eq!(diagnostics[0].origin, PluginOrigin::User(path));
        assert!(diagnostics[0].message.contains("filter failed"));
    }
}

#[derive(Clone, Copy)]
enum MetadataProfile {
    StrictFrontmatter,
    BodyFallback,
    ProviderFrontmatter,
}

pub fn is_manual_skill(skill_dir: &Path) -> bool {
    let Some(metadata) = read_metadata(&skill_dir.join("SKILL.md")) else {
        return false;
    };
    frontmatter_visibility(&metadata) == SkillVisibility::ManualOnly || codex_manual_only(skill_dir)
}

/// The desktop's Global project is represented by scanning `home` as the
/// selected path. It must not be treated as an ordinary project whose parent
/// directories contribute project-local compatibility roots.
fn is_global_context(context: &DiscoveryContext) -> bool {
    same_directory(&context.cwd, &context.home)
}

pub(crate) fn same_directory(left: &Path, right: &Path) -> bool {
    left == right
        || left
            .canonicalize()
            .ok()
            .zip(right.canonicalize().ok())
            .is_some_and(|(left, right)| left == right)
}

pub(crate) fn find_repository_root(path: &Path) -> Option<PathBuf> {
    path.ancestors()
        .find(|dir| dir.join(".git").is_dir() || dir.join(".git").is_file())
        .map(Path::to_path_buf)
}

pub(crate) fn codex_home(context: &DiscoveryContext) -> PathBuf {
    env::var_os("CODEX_HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| context.home.join(".codex"))
}

pub(crate) fn pi_package_skill_roots(
    settings_path: &Path,
    install_root: &Path,
    scope: SkillScope,
) -> Vec<SkillRoot> {
    let Ok(content) = fs::read_to_string(settings_path) else {
        return Vec::new();
    };
    let Ok(settings) = serde_json::from_str::<serde_json::Value>(&normalize_jsonc(&content)) else {
        return Vec::new();
    };
    let Some(packages) = settings.get("packages").and_then(|value| value.as_array()) else {
        return Vec::new();
    };
    let mut roots = Vec::new();
    for package in packages {
        let source = package
            .as_str()
            .or_else(|| package.get("source").and_then(|value| value.as_str()));
        let Some(package_name) = source.and_then(pi_npm_package_name) else {
            continue;
        };
        let package_root = install_root.join(package_name);
        let manifest = fs::read_to_string(package_root.join("package.json"))
            .ok()
            .and_then(|content| serde_json::from_str::<serde_json::Value>(&content).ok());
        let entries = manifest
            .as_ref()
            .and_then(|manifest| manifest.pointer("/pi/skills"))
            .and_then(|value| value.as_array());
        if let Some(entries) = entries {
            for entry in entries.iter().filter_map(|value| value.as_str()) {
                if entry.starts_with('!') || entry.contains('*') {
                    continue;
                }
                let path = package_root.join(entry);
                roots.push(if path.is_file() {
                    SkillRoot::exact(path, scope)
                } else {
                    SkillRoot::new(path, scope).with_root_markdown()
                });
            }
        } else {
            roots.push(SkillRoot::new(package_root.join("skills"), scope).with_root_markdown());
        }
    }
    roots
}

fn pi_npm_package_name(source: &str) -> Option<&str> {
    let source = source.strip_prefix("npm:").unwrap_or(source);
    if source.starts_with("git:") || source.contains("://") || source.starts_with("github:") {
        return None;
    }
    if source.starts_with('@') {
        let slash = source.find('/')?;
        let version = source[slash + 1..]
            .find('@')
            .map(|offset| slash + 1 + offset)
            .unwrap_or(source.len());
        Some(&source[..version])
    } else {
        Some(source.split('@').next().unwrap_or(source))
    }
}

fn resolve_agent_path(value: &str, home: &Path, relative_base: &Path) -> PathBuf {
    if value == "~" {
        return home.to_path_buf();
    }
    if let Some(relative) = value.strip_prefix("~/") {
        return home.join(relative);
    }
    let path = PathBuf::from(value);
    if path.is_absolute() {
        path
    } else {
        relative_base.join(path)
    }
}

#[cfg(test)]
fn compatible_filesystem_roots(
    context: &DiscoveryContext,
    project_relative: &[&str],
    user_relative: &[&str],
    extra_env: Option<&str>,
) -> Vec<SkillRoot> {
    let mut roots = Vec::new();
    if !is_global_context(context) {
        for dir in cwd_to_boundary(&context.cwd, context.repository_root.as_deref()) {
            for relative in project_relative {
                roots.push(SkillRoot::new(dir.join(relative), SkillScope::Repository));
            }
        }
    }
    for relative in user_relative {
        roots.push(SkillRoot::new(
            context.home.join(relative),
            SkillScope::User,
        ));
    }
    if let Some(name) = extra_env {
        if let Some(value) = env::var_os(name) {
            roots.extend(env::split_paths(&value).map(|path| {
                let path = if path.is_absolute() {
                    path
                } else {
                    context.cwd.join(path)
                };
                SkillRoot::new(path, SkillScope::User).with_root_markdown()
            }));
        }
    }
    roots
}

fn compatible_skill_is_valid(metadata: &SkillMetadata) -> bool {
    metadata.has_explicit_description
        && !metadata.description.trim().is_empty()
        && metadata.description.encode_utf16().count() <= 1_024
        && valid_agent_skill_name(&metadata.name)
}

fn render_name_description_catalog(skills: &[EffectiveSkill]) -> String {
    if skills.is_empty() {
        return String::new();
    }
    let body = skills
        .iter()
        .map(|skill| {
            format!(
                "  <skill>\n    <name>{}</name>\n    <description>{}</description>\n  </skill>",
                xml_escape(&skill.name),
                xml_escape(&skill.description)
            )
        })
        .collect::<Vec<_>>()
        .join("\n");
    format!("<available_skills>\n{body}\n</available_skills>")
}

fn path_derived_skill_id(root: &SkillRoot, skill_dir: &Path, skill_file: &Path) -> String {
    if let Ok(relative) = skill_dir.strip_prefix(&root.path) {
        if let Some(name) = relative.file_name() {
            return name.to_string_lossy().into_owned();
        }
    }
    skill_file
        .file_stem()
        .map(|name| name.to_string_lossy().into_owned())
        .unwrap_or_else(|| "SKILL".to_string())
}

pub(crate) fn openclaw_plugin_roots(
    config: &serde_json::Value,
    state_dir: &Path,
    context: &DiscoveryContext,
) -> Vec<SkillRoot> {
    if config
        .pointer("/plugins/enabled")
        .and_then(|value| value.as_bool())
        == Some(false)
    {
        return Vec::new();
    }
    let allow = config
        .pointer("/plugins/allow")
        .and_then(|value| value.as_array())
        .map(|values| {
            values
                .iter()
                .filter_map(|value| value.as_str())
                .map(str::to_string)
                .collect::<HashSet<_>>()
        });
    let deny = config
        .pointer("/plugins/deny")
        .and_then(|value| value.as_array())
        .into_iter()
        .flatten()
        .filter_map(|value| value.as_str())
        .map(str::to_string)
        .collect::<HashSet<_>>();
    let mut candidates = Vec::new();
    if let Ok(entries) = fs::read_dir(state_dir.join("extensions")) {
        candidates.extend(entries.flatten().map(|entry| entry.path()));
    }
    if let Some(paths) = config
        .pointer("/plugins/load/paths")
        .and_then(|value| value.as_array())
    {
        candidates.extend(
            paths
                .iter()
                .filter_map(|value| value.as_str())
                .map(|value| resolve_agent_path(value, &context.home, state_dir)),
        );
    }
    let mut seen = HashSet::new();
    let mut roots = Vec::new();
    for candidate in candidates {
        let plugin_root = if candidate.is_file() {
            candidate.parent().unwrap_or(&candidate).to_path_buf()
        } else {
            candidate
        };
        let canonical = fs::canonicalize(&plugin_root).unwrap_or_else(|_| plugin_root.clone());
        if !seen.insert(canonical) {
            continue;
        }
        let manifest_path = plugin_root.join("openclaw.plugin.json");
        let Ok(content) = fs::read_to_string(manifest_path) else {
            continue;
        };
        let Ok(manifest) = serde_json::from_str::<serde_json::Value>(&content) else {
            continue;
        };
        let Some(id) = manifest.get("id").and_then(|value| value.as_str()) else {
            continue;
        };
        let entry_disabled = config
            .get("plugins")
            .and_then(|plugins| plugins.get("entries"))
            .and_then(|entries| entries.get(id))
            .and_then(|entry| entry.get("enabled"))
            .and_then(|value| value.as_bool())
            == Some(false);
        if deny.contains(id)
            || allow.as_ref().is_some_and(|allow| !allow.contains(id))
            || entry_disabled
        {
            continue;
        }
        let display_name = manifest
            .get("name")
            .and_then(|value| value.as_str())
            .unwrap_or(id);
        let skill_paths = manifest
            .get("skills")
            .and_then(|value| value.as_array())
            .into_iter()
            .flatten()
            .filter_map(|value| value.as_str());
        for relative in skill_paths {
            let relative = PathBuf::from(relative);
            if !relative.is_absolute()
                && !relative.components().any(|part| part.as_os_str() == "..")
            {
                roots.push(SkillRoot::plugin(
                    plugin_root.join(relative),
                    SkillScope::User,
                    id,
                    display_name,
                ));
            }
        }
    }
    roots
}

fn claude_settings_files(context: &DiscoveryContext) -> Vec<PathBuf> {
    let project_root = context.repository_root.as_deref().unwrap_or(&context.cwd);
    let mut files = vec![context.home.join(".claude/settings.json")];
    files.extend([
        project_root.join(".claude/settings.json"),
        project_root.join(".claude/settings.local.json"),
    ]);
    #[cfg(target_os = "macos")]
    files.push(PathBuf::from(
        "/Library/Application Support/ClaudeCode/managed-settings.json",
    ));
    #[cfg(all(unix, not(target_os = "macos")))]
    files.push(PathBuf::from("/etc/claude-code/managed-settings.json"));
    files
}

pub(crate) fn claude_plugin_roots(context: &DiscoveryContext) -> Vec<SkillRoot> {
    let mut enabled = HashSet::new();
    for file in claude_settings_files(context) {
        let Ok(content) = fs::read_to_string(file) else {
            continue;
        };
        let Ok(value) = serde_json::from_str::<serde_json::Value>(&content) else {
            continue;
        };
        if let Some(plugins) = value
            .get("enabledPlugins")
            .and_then(|value| value.as_object())
        {
            for (id, state) in plugins {
                if state.as_bool() == Some(true) {
                    enabled.insert(id.clone());
                } else if state.as_bool() == Some(false) {
                    enabled.remove(id);
                }
            }
        }
    }
    let path = context.home.join(".claude/plugins/installed_plugins.json");
    let Ok(content) = fs::read_to_string(path) else {
        return Vec::new();
    };
    let Ok(value) = serde_json::from_str::<serde_json::Value>(&content) else {
        return Vec::new();
    };
    let Some(plugins) = value.get("plugins").and_then(|value| value.as_object()) else {
        return Vec::new();
    };
    let project_root = context.repository_root.as_deref().unwrap_or(&context.cwd);
    let global_only = is_global_context(context);
    let mut roots = Vec::new();
    for (id, installations) in plugins {
        if !enabled.contains(id) {
            continue;
        }
        let Some(installations) = installations.as_array() else {
            continue;
        };
        for installation in installations {
            let scope = installation.get("scope").and_then(|value| value.as_str());
            let applies = scope == Some("user")
                || (!global_only
                    && scope == Some("project")
                    && installation
                        .get("projectPath")
                        .and_then(|value| value.as_str())
                        .is_some_and(|path| Path::new(path) == project_root));
            if !applies {
                continue;
            }
            if let Some(path) = installation
                .get("installPath")
                .and_then(|value| value.as_str())
            {
                let scope = match scope {
                    Some("project") => SkillScope::Repository,
                    Some("user") => SkillScope::User,
                    _ => SkillScope::System,
                };
                let plugin_name = plugin_display_fallback(id);
                roots.extend(plugin_skill_roots(
                    Path::new(path),
                    ".claude-plugin/plugin.json",
                    id,
                    "skills",
                    scope,
                    plugin_name,
                ));
            }
        }
    }
    roots
}

#[derive(Default, Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct OpenCodeConfigSnapshot {
    skill_paths: Vec<(PathBuf, SkillScope)>,
    permission_rules: Vec<(String, String)>,
}

fn opencode_config_home(context: &DiscoveryContext) -> PathBuf {
    env::var_os("XDG_CONFIG_HOME")
        .map(PathBuf::from)
        .unwrap_or_else(|| context.home.join(".config"))
        .join("opencode")
}

pub(crate) fn opencode_config(context: &DiscoveryContext) -> OpenCodeConfigSnapshot {
    let config_home = opencode_config_home(context);
    let mut files = vec![
        (config_home.join("opencode.json"), SkillScope::User),
        (config_home.join("opencode.jsonc"), SkillScope::User),
    ];
    if let Some(custom) = env::var_os("OPENCODE_CONFIG").map(PathBuf::from) {
        files.push((custom, SkillScope::User));
    }
    if !is_global_context(context) {
        let project_configs = cwd_to_boundary(&context.cwd, context.repository_root.as_deref())
            .into_iter()
            .rev()
            .flat_map(|dir| [dir.join("opencode.json"), dir.join("opencode.jsonc")])
            .filter(|path| path.is_file());
        files.extend(project_configs.map(|path| (path, SkillScope::Repository)));
        if let Some(project_config) = env::var_os("OPENCODE_PROJECT_CONFIG").map(PathBuf::from) {
            files.push((project_config, SkillScope::Repository));
        }
    }
    #[cfg(target_os = "macos")]
    files.extend([
        (
            PathBuf::from("/Library/Application Support/opencode/opencode.json"),
            SkillScope::System,
        ),
        (
            PathBuf::from("/Library/Application Support/opencode/opencode.jsonc"),
            SkillScope::System,
        ),
    ]);

    let mut snapshot = OpenCodeConfigSnapshot::default();
    let mut default_agent = "build".to_string();
    let mut values = Vec::new();
    for (file, scope) in files {
        let Ok(content) = fs::read_to_string(file) else {
            continue;
        };
        let Ok(value) = serde_json::from_str::<serde_json::Value>(&normalize_jsonc(&content))
        else {
            continue;
        };
        if let Some(agent) = value.get("default_agent").and_then(|value| value.as_str()) {
            default_agent = agent.to_string();
        }
        values.push((value, scope));
    }
    for (value, scope) in values {
        let skill_paths = value
            .get("skills")
            .and_then(|skills| skills.as_array())
            .or_else(|| {
                value
                    .get("skills")
                    .and_then(|skills| skills.get("paths"))
                    .and_then(|paths| paths.as_array())
            });
        if let Some(paths) = skill_paths {
            for path in paths.iter().filter_map(|value| value.as_str()) {
                if !path.starts_with("http://") && !path.starts_with("https://") {
                    snapshot
                        .skill_paths
                        .push((expand_user_path(path, context), scope));
                }
            }
        }
        append_opencode_permission_rules(
            value
                .get("permissions")
                .or_else(|| value.get("permission").and_then(|value| value.get("skill"))),
            &mut snapshot.permission_rules,
        );
        append_opencode_permission_rules(
            value
                .get("agents")
                .or_else(|| value.get("agent"))
                .and_then(|value| value.get(&default_agent))
                .and_then(|value| {
                    value
                        .get("permissions")
                        .or_else(|| value.get("permission").and_then(|value| value.get("skill")))
                }),
            &mut snapshot.permission_rules,
        );
    }
    snapshot
}

fn append_opencode_permission_rules(
    value: Option<&serde_json::Value>,
    rules: &mut Vec<(String, String)>,
) {
    let Some(value) = value else { return };
    if let Some(action) = value.as_str() {
        rules.push(("*".to_string(), action.to_string()));
    } else if let Some(entries) = value.as_array() {
        for entry in entries {
            if entry
                .get("action")
                .and_then(|value| value.as_str())
                .is_some_and(|action| action != "skill")
            {
                continue;
            }
            let Some(resource) = entry
                .get("resource")
                .or_else(|| entry.get("pattern"))
                .and_then(|value| value.as_str())
            else {
                continue;
            };
            let Some(effect) = entry
                .get("effect")
                .or_else(|| entry.get("action"))
                .and_then(|value| value.as_str())
            else {
                continue;
            };
            rules.push((resource.to_string(), effect.to_string()));
        }
    } else if let Some(entries) = value.as_object() {
        for (pattern, action) in entries {
            if let Some(action) = action.as_str() {
                rules.push((pattern.clone(), action.to_string()));
            }
        }
    }
}

fn expand_user_path(value: &str, context: &DiscoveryContext) -> PathBuf {
    if let Some(relative) = value.strip_prefix("~/") {
        context.home.join(relative)
    } else {
        let path = PathBuf::from(value);
        if path.is_absolute() {
            path
        } else {
            context.cwd.join(path)
        }
    }
}

pub(crate) fn wildcard_match(pattern: &str, value: &str) -> bool {
    let parts = pattern.split('*').collect::<Vec<_>>();
    if parts.len() == 1 {
        return pattern == value;
    }
    let mut rest = value;
    for (index, part) in parts.iter().enumerate() {
        if part.is_empty() {
            continue;
        }
        let Some(position) = rest.find(part) else {
            return false;
        };
        if index == 0 && !pattern.starts_with('*') && position != 0 {
            return false;
        }
        rest = &rest[position + part.len()..];
    }
    pattern.ends_with('*') || rest.is_empty()
}

pub(crate) fn normalize_jsonc(content: &str) -> String {
    let mut without_comments = String::with_capacity(content.len());
    let mut chars = content.chars().peekable();
    let mut in_string = false;
    let mut escaped = false;
    let mut line_comment = false;
    let mut block_comment = false;
    while let Some(ch) = chars.next() {
        if line_comment {
            if ch == '\n' {
                line_comment = false;
                without_comments.push(ch);
            }
            continue;
        }
        if block_comment {
            if ch == '*' && chars.peek() == Some(&'/') {
                chars.next();
                block_comment = false;
            }
            continue;
        }
        if in_string {
            without_comments.push(ch);
            if escaped {
                escaped = false;
            } else if ch == '\\' {
                escaped = true;
            } else if ch == '"' {
                in_string = false;
            }
            continue;
        }
        if ch == '"' {
            in_string = true;
            without_comments.push(ch);
        } else if ch == '/' && chars.peek() == Some(&'/') {
            chars.next();
            line_comment = true;
        } else if ch == '/' && chars.peek() == Some(&'*') {
            chars.next();
            block_comment = true;
        } else {
            without_comments.push(ch);
        }
    }

    let mut normalized = String::with_capacity(without_comments.len());
    let chars = without_comments.chars().collect::<Vec<_>>();
    let mut index = 0;
    let mut in_string = false;
    let mut escaped = false;
    while index < chars.len() {
        let ch = chars[index];
        if in_string {
            normalized.push(ch);
            if escaped {
                escaped = false;
            } else if ch == '\\' {
                escaped = true;
            } else if ch == '"' {
                in_string = false;
            }
            index += 1;
            continue;
        }
        if ch == '"' {
            in_string = true;
            normalized.push(ch);
            index += 1;
            continue;
        }
        if ch == ',' {
            let mut next = index + 1;
            while next < chars.len() && chars[next].is_whitespace() {
                next += 1;
            }
            if next < chars.len() && matches!(chars[next], '}' | ']') {
                index += 1;
                continue;
            }
        }
        normalized.push(ch);
        index += 1;
    }
    normalized
}

fn plugin_skill_roots(
    plugin_root: &Path,
    manifest_relative_path: &str,
    plugin_id: &str,
    fallback_skill_path: &str,
    scope: SkillScope,
    fallback_display_name: &str,
) -> Vec<SkillRoot> {
    let manifest_path = plugin_root.join(manifest_relative_path);
    let (display_name, skill_paths) = if manifest_path.is_file() {
        let Ok(content) = fs::read_to_string(&manifest_path) else {
            return Vec::new();
        };
        let Ok(manifest) = serde_json::from_str::<serde_json::Value>(&content) else {
            return Vec::new();
        };
        let display_name = manifest
            .get("interface")
            .and_then(|interface| interface.get("displayName"))
            .or_else(|| manifest.get("displayName"))
            .or_else(|| manifest.get("display_name"))
            .or_else(|| manifest.get("name"))
            .and_then(|value| value.as_str())
            .filter(|value| !value.trim().is_empty())
            .unwrap_or(fallback_display_name)
            .to_string();
        let skills_value = manifest
            .get("paths")
            .and_then(|paths| paths.get("skills"))
            .or_else(|| manifest.get("skills"));
        let paths = match skills_value {
            None => vec![fallback_skill_path.to_string()],
            Some(serde_json::Value::String(path)) => vec![path.clone()],
            Some(serde_json::Value::Array(paths)) => paths
                .iter()
                .filter_map(|path| path.as_str())
                .map(str::to_string)
                .collect::<Vec<_>>(),
            // An explicitly empty or malformed contribution is not an
            // invitation to scan the entire plugin cache.
            Some(_) => Vec::new(),
        };
        (display_name, paths)
    } else {
        (
            fallback_display_name.to_string(),
            vec![fallback_skill_path.to_string()],
        )
    };
    let source = SkillSource::Plugin {
        id: plugin_id.to_string(),
        display_name,
    };
    skill_paths
        .into_iter()
        .filter_map(|relative| {
            let relative = PathBuf::from(relative);
            if relative.is_absolute() {
                return None;
            }
            let path = plugin_root.join(relative);
            if path.is_file() {
                Some(SkillRoot::exact(path, scope).with_source(source.clone()))
            } else {
                Some(SkillRoot::new(path, scope).with_source(source.clone()))
            }
        })
        .collect()
}

fn plugin_display_fallback(plugin_id: &str) -> &str {
    plugin_id
        .split_once('@')
        .map(|(plugin, _)| plugin)
        .unwrap_or(plugin_id)
}

const AGENT_PLUGIN_MANIFEST: &str = "plugin.json";
const AGENT_PLUGIN_SCHEMA: &str = "https://agent-plugins.org/schemas/1.0.0/plugin.schema.json";
const AGENT_PLUGIN_SCHEMA_PREFIX: &str = "https://agent-plugins.org/schemas/";
const CODEX_LEGACY_PLUGIN_MANIFESTS: &[&str] = &[
    ".codex-plugin/plugin.json",
    ".claude-plugin/plugin.json",
    ".cursor-plugin/plugin.json",
];

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum CodexPluginManifestFormat {
    AgentPlugin,
    Legacy,
}

fn codex_plugin_manifest(plugin_root: &Path) -> Option<(&'static str, CodexPluginManifestFormat)> {
    let agent_manifest = plugin_root.join(AGENT_PLUGIN_MANIFEST);
    match fs::symlink_metadata(&agent_manifest) {
        Ok(metadata) if metadata.file_type().is_symlink() || !metadata.file_type().is_file() => {
            return None;
        }
        Ok(_) => {
            if let Ok(content) = fs::read_to_string(&agent_manifest)
                && let Ok(manifest) = serde_json::from_str::<serde_json::Value>(&content)
                && let Some(schema) = manifest.get("$schema").and_then(|value| value.as_str())
            {
                if schema == AGENT_PLUGIN_SCHEMA {
                    return Some((
                        AGENT_PLUGIN_MANIFEST,
                        CodexPluginManifestFormat::AgentPlugin,
                    ));
                }
                if schema.starts_with(AGENT_PLUGIN_SCHEMA_PREFIX) {
                    return None;
                }
            }
        }
        Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
        Err(_) => return None,
    }

    for relative_path in CODEX_LEGACY_PLUGIN_MANIFESTS {
        let manifest = plugin_root.join(relative_path);
        let parent = manifest.parent()?;
        match fs::symlink_metadata(parent) {
            Ok(metadata) if !metadata.file_type().is_dir() => return None,
            Ok(_) => {}
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => continue,
            Err(_) => return None,
        }
        match fs::symlink_metadata(&manifest) {
            Ok(metadata) if metadata.file_type().is_file() => {
                return Some((relative_path, CodexPluginManifestFormat::Legacy));
            }
            Ok(_) => return None,
            Err(error) if error.kind() == std::io::ErrorKind::NotFound => {}
            Err(_) => return None,
        }
    }
    None
}

fn codex_agent_plugin_display_name(
    plugin_root: &Path,
    manifest: &serde_json::Value,
    fallback: &str,
) -> String {
    let inline_extension = manifest.pointer("/extensions/com.openai");
    let inline_display_name = inline_extension
        .and_then(|extension| extension.pointer("/interface/displayName"))
        .and_then(serde_json::Value::as_str);
    let overlay_display_name = inline_extension.is_none().then(|| {
        fs::read_to_string(plugin_root.join(".codex-plugin/plugin.json"))
            .ok()
            .and_then(|content| serde_json::from_str::<serde_json::Value>(&content).ok())
            .and_then(|overlay| {
                overlay
                    .pointer("/interface/displayName")
                    .and_then(serde_json::Value::as_str)
                    .map(str::to_string)
            })
    });
    inline_display_name
        .map(str::to_string)
        .or_else(|| overlay_display_name.flatten())
        .or_else(|| {
            manifest
                .get("name")
                .and_then(serde_json::Value::as_str)
                .map(str::to_string)
        })
        .filter(|name| !name.trim().is_empty())
        .unwrap_or_else(|| fallback.to_string())
}

fn codex_plugin_skill_roots(
    plugin_root: &Path,
    plugin_id: &str,
    fallback_display_name: &str,
) -> Vec<SkillRoot> {
    let Some((manifest_relative_path, format)) = codex_plugin_manifest(plugin_root) else {
        return Vec::new();
    };
    match format {
        CodexPluginManifestFormat::AgentPlugin => {
            let Ok(content) = fs::read_to_string(plugin_root.join(manifest_relative_path)) else {
                return Vec::new();
            };
            let Ok(manifest) = serde_json::from_str::<serde_json::Value>(&content) else {
                return Vec::new();
            };
            let display_name =
                codex_agent_plugin_display_name(plugin_root, &manifest, fallback_display_name);
            vec![
                SkillRoot::plugin(
                    plugin_root.join("skills"),
                    SkillScope::System,
                    plugin_id,
                    display_name,
                )
                .direct_children(),
            ]
        }
        CodexPluginManifestFormat::Legacy => plugin_skill_roots(
            plugin_root,
            manifest_relative_path,
            plugin_id,
            "skills",
            SkillScope::System,
            fallback_display_name,
        ),
    }
}

pub(crate) fn codex_plugin_roots(codex_home: &Path) -> Vec<SkillRoot> {
    let Ok(config) = fs::read_to_string(codex_home.join("config.toml")) else {
        return Vec::new();
    };
    enabled_plugin_ids(&config)
        .into_iter()
        .filter_map(|id| {
            let (plugin, marketplace) = id.rsplit_once('@')?;
            let versions = codex_home
                .join("plugins/cache")
                .join(marketplace)
                .join(plugin);
            let version = fs::read_dir(versions)
                .ok()?
                .filter_map(Result::ok)
                .filter(|entry| entry.path().is_dir())
                .max_by_key(|entry| entry.file_name())?;
            let plugin_root = version.path();
            let display_name = plugin_display_fallback(plugin);
            Some(codex_plugin_skill_roots(&plugin_root, &id, display_name))
        })
        .flatten()
        .collect()
}

fn enabled_plugin_ids(config: &str) -> Vec<String> {
    let Ok(config) = toml::from_str::<toml::Value>(config) else {
        return Vec::new();
    };
    let Some(plugins) = config.get("plugins").and_then(toml::Value::as_table) else {
        return Vec::new();
    };
    let mut enabled = plugins
        .iter()
        .filter(|(_, plugin)| {
            plugin.as_table().is_some_and(|plugin| {
                plugin
                    .get("enabled")
                    .and_then(toml::Value::as_bool)
                    .unwrap_or(true)
            })
        })
        .map(|(id, _)| id.clone())
        .collect::<Vec<_>>();
    enabled.sort();
    enabled
}

#[cfg(test)]
fn codex_disabled_skills(codex_home: &Path, home: &Path) -> HashSet<PathBuf> {
    let Ok(config) = fs::read_to_string(codex_home.join("config.toml")) else {
        return HashSet::new();
    };
    skill_config_entries(&config)
        .into_iter()
        .filter(|(_, enabled)| !enabled)
        .map(|(path, _)| {
            let path = resolve_agent_path(&path.to_string_lossy(), home, codex_home);
            fs::canonicalize(&path).unwrap_or(path)
        })
        .collect()
}

#[cfg(test)]
fn skill_config_entries(config: &str) -> Vec<(PathBuf, bool)> {
    let Ok(config) = toml::from_str::<toml::Value>(config) else {
        return Vec::new();
    };
    config
        .get("skills")
        .and_then(|skills| skills.get("config"))
        .and_then(toml::Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(|entry| {
            let path = entry.get("path")?.as_str()?;
            let enabled = entry
                .get("enabled")
                .and_then(toml::Value::as_bool)
                .unwrap_or(true);
            Some((PathBuf::from(path), enabled))
        })
        .collect()
}

pub(crate) fn cwd_to_boundary(cwd: &Path, boundary: Option<&Path>) -> Vec<PathBuf> {
    let mut result = Vec::new();
    for dir in cwd.ancestors() {
        result.push(dir.to_path_buf());
        if boundary.is_some_and(|root| root == dir) {
            break;
        }
    }
    result
}

fn read_metadata(path: &Path) -> Option<SkillMetadata> {
    read_metadata_with_profile(path, MetadataProfile::StrictFrontmatter)
}

fn read_metadata_with_profile(path: &Path, profile: MetadataProfile) -> Option<SkillMetadata> {
    let content = fs::read_to_string(path).ok()?;
    let fallback = if path.file_name().is_some_and(|name| name == "SKILL.md") {
        path.parent()?.file_name()?.to_string_lossy().into_owned()
    } else {
        path.file_stem()?.to_string_lossy().into_owned()
    };
    let parsed = yaml_frontmatter(&content)
        .and_then(|frontmatter| serde_yaml::from_str::<SkillFrontmatter>(frontmatter).ok());
    if matches!(profile, MetadataProfile::StrictFrontmatter) && parsed.is_none() {
        return None;
    }
    let parsed = parsed.unwrap_or_default();
    let has_explicit_description = parsed.description.is_some();
    Some(SkillMetadata {
        name: parsed
            .name
            .filter(|s| !s.trim().is_empty())
            .unwrap_or(fallback),
        description: parsed.description.unwrap_or_else(|| {
            if matches!(profile, MetadataProfile::ProviderFrontmatter) {
                String::new()
            } else {
                first_body_paragraph(&content)
            }
        }),
        has_explicit_description,
        when_to_use: parsed.when_to_use,
        source_path: path.to_path_buf(),
    })
}

fn first_body_paragraph(content: &str) -> String {
    let has_frontmatter = yaml_frontmatter(content).is_some();
    let mut delimiters = if has_frontmatter { 0 } else { 2 };
    let mut paragraph = Vec::new();
    for line in content.lines() {
        if has_frontmatter && line.trim() == "---" && delimiters < 2 {
            delimiters += 1;
            continue;
        }
        if delimiters < 2 {
            continue;
        }
        if line.trim().is_empty() {
            if !paragraph.is_empty() {
                break;
            }
            continue;
        }
        paragraph.push(line.trim());
    }
    paragraph.join(" ")
}

pub(crate) fn truncate_chars(value: &str, limit: usize) -> String {
    if value.chars().count() <= limit {
        return value.to_string();
    }
    let mut result = value
        .chars()
        .take(limit.saturating_sub(1))
        .collect::<String>();
    result.push('…');
    result
}

/// Lightweight, provider-independent estimate used when an exact tokenizer is
/// not available.  Every provider passes its final rendered catalog here, so
/// fixed prompt markup, escaping and path fields are included consistently.
fn approx_token_count(rendered: &str) -> usize {
    rendered.len().div_ceil(4)
}

fn valid_agent_skill_name(name: &str) -> bool {
    !name.is_empty()
        && name.len() <= 64
        && !name.starts_with('-')
        && !name.ends_with('-')
        && !name.contains("--")
        && name
            .bytes()
            .all(|byte| byte.is_ascii_lowercase() || byte.is_ascii_digit() || byte == b'-')
}

fn yaml_frontmatter(content: &str) -> Option<&str> {
    let rest = content
        .strip_prefix("---\r\n")
        .or_else(|| content.strip_prefix("---\n"))?;
    let lf = rest.find("\n---\n").map(|at| (at, 5));
    let crlf = rest.find("\r\n---\r\n").map(|at| (at, 9));
    let eof = rest.strip_suffix("\n---").map(|body| (body.len(), 4));
    let (end, _) = [lf, crlf, eof]
        .into_iter()
        .flatten()
        .min_by_key(|(at, _)| *at)?;
    Some(&rest[..end])
}

fn frontmatter_visibility(metadata: &SkillMetadata) -> SkillVisibility {
    let Ok(content) = fs::read_to_string(&metadata.source_path) else {
        return SkillVisibility::Automatic;
    };
    parse_visibility(&content)
}

fn parse_visibility(content: &str) -> SkillVisibility {
    let Some(frontmatter) = yaml_frontmatter(content) else {
        return SkillVisibility::Automatic;
    };
    let Ok(parsed) = serde_yaml::from_str::<SkillFrontmatter>(frontmatter) else {
        return SkillVisibility::Automatic;
    };
    if parsed.disable_model_invocation {
        SkillVisibility::ManualOnly
    } else if parsed.paths.as_ref().is_some_and(yaml_paths_configured) {
        SkillVisibility::Conditional
    } else {
        SkillVisibility::Automatic
    }
}

fn yaml_paths_configured(value: &serde_yaml::Value) -> bool {
    match value {
        serde_yaml::Value::Null => false,
        serde_yaml::Value::String(value) => !value.trim().is_empty(),
        serde_yaml::Value::Sequence(values) => !values.is_empty(),
        _ => true,
    }
}

fn codex_manual_only(skill_dir: &Path) -> bool {
    let path = skill_dir.join("agents/openai.yaml");
    let Ok(content) = fs::read_to_string(path) else {
        return false;
    };
    serde_yaml::from_str::<OpenAiMetadata>(&content)
        .ok()
        .and_then(|data| data.policy)
        .and_then(|policy| policy.allow_implicit_invocation)
        .is_some_and(|allowed| !allowed)
}

pub(crate) fn xml_escape(value: &str) -> String {
    value
        .replace('&', "&amp;")
        .replace('<', "&lt;")
        .replace('>', "&gt;")
        .replace('"', "&quot;")
        .replace('\'', "&apos;")
}

#[derive(Default, Deserialize)]
struct SkillFrontmatter {
    name: Option<String>,
    description: Option<String>,
    when_to_use: Option<String>,
    #[serde(default, rename = "disable-model-invocation")]
    disable_model_invocation: bool,
    paths: Option<serde_yaml::Value>,
}

#[derive(Deserialize)]
struct OpenAiMetadata {
    policy: Option<OpenAiPolicy>,
}

#[derive(Deserialize)]
struct OpenAiPolicy {
    allow_implicit_invocation: Option<bool>,
}

#[cfg(test)]
pub(crate) fn compatible_roots_for_test(
    cwd: &Path,
    home: &Path,
    repo_root: Option<&Path>,
    project: &[&str],
    user: &[&str],
    extra_env: Option<&str>,
) -> Vec<(PathBuf, SkillScope, bool)> {
    let context = DiscoveryContext {
        cwd: cwd.to_path_buf(),
        home: home.to_path_buf(),
        repository_root: repo_root.map(Path::to_path_buf),
    };
    compatible_filesystem_roots(&context, project, user, extra_env)
        .into_iter()
        .map(|root| (root.path, root.scope, root.include_root_markdown))
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;
    use tempfile::tempdir;

    fn write_skill(root: &Path, name: &str, extra: &str) {
        let dir = root.join(name);
        fs::create_dir_all(&dir).unwrap();
        fs::write(
            dir.join("SKILL.md"),
            format!("---\nname: {name}\ndescription: Test\n{extra}---\nBody"),
        )
        .unwrap();
    }

    #[test]
    fn manual_skills_are_discovered_but_not_counted() {
        let temp = tempdir().unwrap();
        let project = temp.path().join("repo/subdir");
        fs::create_dir_all(project.join(".agents/skills")).unwrap();
        fs::create_dir_all(temp.path().join("repo/.git")).unwrap();
        write_skill(&project.join(".agents/skills"), "automatic", "");
        write_skill(
            &project.join(".agents/skills"),
            "manual",
            "disable-model-invocation: true\n",
        );
        let context = DiscoveryContext {
            cwd: project,
            home: temp.path().join("home"),
            repository_root: Some(temp.path().join("repo")),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("pi"), &context).unwrap();
        assert_eq!(estimate.discovered_count, 2);
        assert_eq!(estimate.model_visible_count, 1);
        assert_eq!(estimate.manual_only_count, 1);
    }

    #[test]
    fn codex_openai_policy_marks_manual_only() {
        let temp = tempdir().unwrap();
        let skill = temp.path().join("demo");
        write_skill(temp.path(), "demo", "");
        fs::create_dir_all(skill.join("agents")).unwrap();
        fs::write(
            skill.join("agents/openai.yaml"),
            "policy:\n  allow_implicit_invocation: false\n",
        )
        .unwrap();
        assert!(is_manual_skill(&skill));
    }

    #[test]
    fn invocation_extensions_are_only_applied_by_providers_that_support_them() {
        let temp = tempdir().unwrap();
        for root in [
            ".claude/skills",
            ".agents/skills",
            ".factory/skills",
            ".grok/skills",
            ".hermes/skills",
            ".gemini/config/skills",
        ] {
            write_skill(
                &temp.path().join("home").join(root),
                "manual",
                "disable-model-invocation: true\nmetadata:\n  opencode:\n    autoinvoke: false\n",
            );
        }
        let context = DiscoveryContext {
            cwd: temp.path().to_path_buf(),
            home: temp.path().join("home"),
            repository_root: None,
        };

        for agent in [
            AgentId::from("claude-code"),
            AgentId::from("cursor"),
            AgentId::from("opencode"),
            AgentId::from("copilot"),
            AgentId::from("droid"),
            AgentId::from("pi"),
            AgentId::from("grok"),
            AgentId::from("openclaw"),
        ] {
            assert_eq!(
                adapters::inspect_agent(&agent, &context)
                    .unwrap()
                    .skills
                    .iter()
                    .find(|skill| skill.name == "manual")
                    .unwrap()
                    .visibility,
                SkillVisibility::ManualOnly,
                "{} should honor its manual invocation metadata",
                crate::agent_plugins::AgentRegistry::global()
                    .agent(agent.as_str())
                    .unwrap()
                    .name
                    .as_str()
            );
        }

        for agent in [
            AgentId::from("antigravity"),
            AgentId::from("amp"),
            AgentId::from("hermes"),
        ] {
            assert_eq!(
                adapters::inspect_agent(&agent, &context)
                    .unwrap()
                    .skills
                    .iter()
                    .find(|skill| skill.name == "manual")
                    .unwrap()
                    .visibility,
                SkillVisibility::Automatic,
                "{} must not honor unsupported invocation metadata",
                crate::agent_plugins::AgentRegistry::global()
                    .agent(agent.as_str())
                    .unwrap()
                    .name
                    .as_str()
            );
        }
    }

    #[test]
    fn codex_token_estimate_is_not_capped_at_two_thousand() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let root = home.join(".codex/skills");
        for index in 0..8 {
            write_skill(&root, &format!("skill-{index}"), "");
        }
        let context = DiscoveryContext {
            cwd: home.clone(),
            home,
            repository_root: None,
        };
        let estimate = adapters::inspect_agent(&AgentId::from("codex"), &context).unwrap();
        let rendered = adapters::render_catalog(&AgentId::from("codex"), &estimate.skills);
        // Fill the catalog to the original 8,001-byte input without hitting
        // the per-description limit or the listing budget.
        let mut remaining = 8_001 - rendered.len();
        for index in 0..8 {
            let padding = remaining.min(1_020);
            remaining -= padding;
            let name = format!("skill-{index}");
            fs::write(
                root.join(&name).join("SKILL.md"),
                format!(
                    "---\nname: {name}\ndescription: Test{}\n---\nBody",
                    "x".repeat(padding)
                ),
            )
            .unwrap();
        }
        assert_eq!(remaining, 0);
        let estimate = adapters::inspect_agent(&AgentId::from("codex"), &context).unwrap();
        assert_eq!(
            adapters::render_catalog(&AgentId::from("codex"), &estimate.skills).len(),
            8_001
        );
        assert_eq!(estimate.estimated_tokens, 2_001);
    }

    #[test]
    fn pi_uses_nearest_skill_when_names_collide() {
        let temp = tempdir().unwrap();
        let repo = temp.path().join("repo");
        let cwd = repo.join("nested");
        fs::create_dir_all(repo.join(".git")).unwrap();
        write_skill(&cwd.join(".agents/skills"), "same", "");
        write_skill(&repo.join(".agents/skills"), "same", "");
        let context = DiscoveryContext {
            cwd: cwd.clone(),
            home: temp.path().join("home"),
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("pi"), &context).unwrap();
        assert_eq!(estimate.discovered_count, 1);
        assert!(estimate.skills[0].path.starts_with(cwd));
    }

    #[test]
    fn pi_only_uses_cwd_pi_directory_and_accepts_root_markdown() {
        let temp = tempdir().unwrap();
        let repo = temp.path().join("repo");
        let cwd = repo.join("nested");
        fs::create_dir_all(cwd.join(".pi/skills")).unwrap();
        fs::create_dir_all(repo.join(".pi/skills")).unwrap();
        fs::create_dir_all(repo.join(".git")).unwrap();
        fs::write(
            cwd.join(".pi/skills/direct.md"),
            "---\nname: direct\ndescription: Direct skill\n---\n",
        )
        .unwrap();
        fs::write(
            cwd.join(".pi/skills/second.md"),
            "---\nname: second\ndescription: Second skill\n---\n",
        )
        .unwrap();
        assert_eq!(
            scanner::scan(
                &SkillRoot::new(cwd.join(".pi/skills"), SkillScope::Local).with_root_markdown(),
                scanner::ScanProfile::PiIgnored,
            )
            .len(),
            2
        );
        assert!(read_metadata(&cwd.join(".pi/skills/direct.md")).is_some());
        write_skill(&repo.join(".pi/skills"), "parent-pi", "");
        let context = DiscoveryContext {
            cwd,
            home: temp.path().join("home"),
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("pi"), &context).unwrap();
        assert_eq!(estimate.discovered_count, 2);
        assert!(estimate.skills.iter().any(|skill| skill.name == "direct"));
        assert!(estimate.skills.iter().any(|skill| skill.name == "second"));
    }

    #[test]
    fn pi_loads_settings_paths_for_other_agent_skill_roots() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let repo = temp.path().join("repo");
        let cwd = repo.join("src");
        fs::create_dir_all(repo.join(".git")).unwrap();
        fs::create_dir_all(&cwd).unwrap();

        write_skill(&home.join(".claude/skills"), "user-claude", "");
        write_skill(&home.join(".codex/skills"), "user-codex", "");
        write_skill(&repo.join(".claude/skills"), "project-claude", "");
        write_skill(&repo.join(".agents/skills"), "shared", "");

        let agent_dir = home.join(".pi/agent");
        fs::create_dir_all(&agent_dir).unwrap();
        fs::write(
            agent_dir.join("settings.json"),
            r#"{"skills":["~/.claude/skills","~/.codex/skills"]}"#,
        )
        .unwrap();
        fs::create_dir_all(cwd.join(".pi")).unwrap();
        fs::write(
            cwd.join(".pi/settings.json"),
            r#"{"skills":["../../.claude/skills"]}"#,
        )
        .unwrap();

        let context = DiscoveryContext {
            cwd,
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("pi"), &context).unwrap();
        for name in ["user-claude", "user-codex", "project-claude", "shared"] {
            assert!(
                estimate.skills.iter().any(|skill| skill.name == name),
                "Pi did not discover configured skill {name}"
            );
        }
    }

    #[test]
    fn pi_loads_static_skills_from_configured_packages() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        let package = project.join(".pi/npm/node_modules/example-pi-package");
        fs::create_dir_all(project.join(".pi")).unwrap();
        fs::create_dir_all(package.join("resources/release")).unwrap();
        fs::write(
            project.join(".pi/settings.json"),
            r#"{"packages":["npm:example-pi-package@1.0.0"]}"#,
        )
        .unwrap();
        fs::write(
            package.join("package.json"),
            r#"{"pi":{"skills":["resources/release"]}}"#,
        )
        .unwrap();
        fs::write(
            package.join("resources/release/SKILL.md"),
            "---\nname: package-release\ndescription: Release from package\n---\n",
        )
        .unwrap();

        let estimate = estimate_project_with_home(&project, &home)
            .into_iter()
            .find(|estimate| estimate.agent == AgentId::from("pi"))
            .unwrap();
        assert!(
            estimate
                .skills
                .iter()
                .any(|skill| skill.name == "package-release")
        );
    }

    #[test]
    fn pi_requires_a_valid_description_and_uses_the_real_prompt_wrapper() {
        let temp = tempdir().unwrap();
        let project = temp.path().join("project");
        fs::create_dir_all(project.join(".pi/skills")).unwrap();
        fs::create_dir_all(project.join(".pi/skills/no-description")).unwrap();
        fs::write(
            project.join(".pi/skills/no-description/SKILL.md"),
            "---\nname: no-description\n---\nBody",
        )
        .unwrap();
        write_skill(&project.join(".pi/skills"), "valid", "");
        let context = DiscoveryContext {
            cwd: project,
            home: temp.path().join("home"),
            repository_root: None,
        };
        let estimate = adapters::inspect_agent(&AgentId::from("pi"), &context).unwrap();
        assert!(
            estimate
                .skills
                .iter()
                .all(|skill| skill.name != "no-description")
        );
        let rendered = adapters::render_catalog(&AgentId::from("pi"), &estimate.skills);
        assert!(rendered.starts_with("\n\nThe following skills provide specialized instructions"));
        assert!(rendered.contains("<location>"));
        assert_eq!(estimate.estimated_tokens, approx_token_count(&rendered));
    }

    #[test]
    fn codex_skill_config_decodes_windows_paths_and_ignores_key_order() {
        let config = r#"
[[skills.config]]
enabled = false
path = "C:\\Users\\test\\skills\\demo\\SKILL.md"
[[skills.config]]
path = 'D:\skills\active\SKILL.md'
"#;
        assert_eq!(
            skill_config_entries(config),
            vec![
                (PathBuf::from(r"C:\Users\test\skills\demo\SKILL.md"), false),
                (PathBuf::from(r"D:\skills\active\SKILL.md"), true),
            ]
        );
    }

    #[test]
    fn codex_config_parsers_only_keep_enabled_plugins_and_disabled_skills() {
        let temp = tempdir().unwrap();
        let skill = temp.path().join("demo/SKILL.md");
        fs::create_dir_all(skill.parent().unwrap()).unwrap();
        fs::write(&skill, "---\nname: demo\ndescription: Test\n---\n").unwrap();
        let config = format!(
            "[plugins.\"on@market\"]\nenabled = true\n\
             [plugins.\"off@market\"]\nenabled = false\n\
             [[skills.config]]\npath = {}\nenabled = false\n",
            toml::Value::String(skill.to_string_lossy().into_owned())
        );
        fs::write(temp.path().join("config.toml"), config.clone()).unwrap();
        assert_eq!(enabled_plugin_ids(&config), vec!["on@market"]);
        let dotted_config = "[plugins]\n\
             \"on@market\".enabled = true\n\
             \"off@market\".enabled = false\n";
        assert_eq!(enabled_plugin_ids(dotted_config), vec!["on@market"]);
        assert!(enabled_plugin_ids("[plugins\ninvalid").is_empty());
        assert!(enabled_plugin_ids("[plugins]\ninvalid = true").is_empty());
        assert!(
            codex_disabled_skills(temp.path(), temp.path())
                .contains(&fs::canonicalize(&skill).unwrap())
        );
        assert_eq!(skill_config_entries(&config), vec![(skill, false)]);
    }

    #[test]
    fn codex_enabled_skill_config_selects_but_does_not_add_a_root() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        let external = temp.path().join("external");
        fs::create_dir_all(home.join(".codex")).unwrap();
        fs::create_dir_all(&project).unwrap();
        write_skill(&external, "configured-only", "");
        fs::write(
            home.join(".codex/config.toml"),
            format!(
                "[[skills.config]]\npath = {}\nenabled = true\n",
                toml::Value::String(external.to_string_lossy().into_owned())
            ),
        )
        .unwrap();

        let estimate = estimate_project_with_home(&project, &home)
            .into_iter()
            .find(|estimate| estimate.agent == AgentId::from("codex"))
            .unwrap();
        assert!(
            !estimate
                .skills
                .iter()
                .any(|skill| skill.name == "configured-only")
        );
    }

    #[test]
    fn claude_uses_direct_children_body_fallback_and_keeps_same_names() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        let project_skill = project.join(".claude/skills/same");
        let user_skill = home.join(".claude/skills/same");
        let nested = project.join(".claude/skills/group/nested");
        fs::create_dir_all(&project_skill).unwrap();
        fs::create_dir_all(&user_skill).unwrap();
        fs::create_dir_all(&nested).unwrap();
        fs::write(
            project_skill.join("SKILL.md"),
            "Project fallback description",
        )
        .unwrap();
        fs::write(user_skill.join("SKILL.md"), "User fallback description").unwrap();
        fs::write(nested.join("SKILL.md"), "Nested description").unwrap();

        let estimate = estimate_project_with_home(&project, &home)
            .into_iter()
            .find(|estimate| estimate.agent == AgentId::from("claude-code"))
            .unwrap();
        assert_eq!(
            estimate
                .skills
                .iter()
                .filter(|skill| skill.name == "same")
                .count(),
            2
        );
        assert!(estimate.skills.iter().any(|skill| {
            skill.name == "same" && skill.description == "Project fallback description"
        }));
        assert!(
            !estimate
                .skills
                .iter()
                .any(|skill| skill.path == nested.join("SKILL.md"))
        );
    }

    #[test]
    fn grok_loads_flat_commands_and_renders_startup_listing_fields() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        let commands = project.join(".grok/commands");
        fs::create_dir_all(&commands).unwrap();
        fs::create_dir_all(commands.join("nested")).unwrap();
        fs::write(commands.join("Release Notes.md"), "Prepare release notes").unwrap();
        fs::write(
            commands.join("nested/SKILL.md"),
            "---\nname: nested-command\ndescription: Must stay hidden\n---\n",
        )
        .unwrap();

        let estimate = estimate_project_with_home(&project, &home)
            .into_iter()
            .find(|estimate| estimate.agent == AgentId::from("grok"))
            .unwrap();
        let command = estimate
            .skills
            .iter()
            .find(|skill| skill.name == "release-notes")
            .unwrap();
        let rendered =
            adapters::render_catalog(&AgentId::from("grok"), std::slice::from_ref(command));
        assert!(rendered.starts_with("<system-reminder>"));
        assert!(rendered.contains("The following skills are available for use:"));
        assert!(rendered.contains("Absolute path:"));
        assert!(rendered.contains(&command.path.display().to_string()));
        assert!(
            !estimate
                .skills
                .iter()
                .any(|skill| skill.name == "nested-command")
        );
    }

    #[test]
    fn groups_agent_specific_names_for_the_same_filesystem_skill() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        let commands = home.join(".claude/commands");
        fs::create_dir_all(&commands).unwrap();
        fs::create_dir_all(&project).unwrap();
        let command = commands.join("build_from_zero.md");
        fs::write(&command, "Build from zero").unwrap();

        let estimates = estimate_project_with_home(&project, &home);
        let groups = group_effective_skills(estimates.iter().flat_map(|estimate| {
            estimate
                .skills
                .iter()
                .map(|skill| (estimate.agent.clone(), skill))
        }));
        let group = groups
            .iter()
            .find(|group| {
                group
                    .entries()
                    .iter()
                    .any(|(_, skill)| skill.path == command)
            })
            .unwrap();
        let names = group
            .entries()
            .iter()
            .map(|(_, skill)| skill.name.as_str())
            .collect::<HashSet<_>>();

        assert_eq!(group.name(), "build_from_zero");
        assert_eq!(names, HashSet::from(["build_from_zero", "build-from-zero"]));
        assert!(
            group
                .entries()
                .iter()
                .any(|(agent, _)| *agent == AgentId::from("claude-code"))
        );
        assert!(
            group
                .entries()
                .iter()
                .any(|(agent, _)| *agent == AgentId::from("grok"))
        );
    }

    #[test]
    fn grok_rekeys_same_scope_frontmatter_collisions_by_directory() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        let skills = project.join(".grok/skills");
        for directory in ["original", "copied"] {
            let path = skills.join(directory);
            fs::create_dir_all(&path).unwrap();
            fs::write(
                path.join("SKILL.md"),
                "---\nname: shared-name\ndescription: Shared\n---\n",
            )
            .unwrap();
        }

        let estimate = estimate_project_with_home(&project, &home)
            .into_iter()
            .find(|estimate| estimate.agent == AgentId::from("grok"))
            .unwrap();
        let names = estimate
            .skills
            .iter()
            .map(|skill| skill.name.as_str())
            .collect::<HashSet<_>>();
        assert!(names.contains("shared-name"));
        assert!(names.contains("copied") || names.contains("original"));
    }

    #[test]
    fn codex_plugin_manifest_paths_and_source_are_preserved() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let codex_home = home.join(".codex");
        let plugin_root = codex_home.join("plugins/cache/market/deployer/1.0.0");
        fs::create_dir_all(plugin_root.join(".codex-plugin")).unwrap();
        fs::write(
            codex_home.join("config.toml"),
            "[plugins.\"deployer@market\"]\nenabled = true\n",
        )
        .unwrap();
        fs::write(
            plugin_root.join(".codex-plugin/plugin.json"),
            r#"{"name":"deployer","interface":{"displayName":"Deployer"},"paths":{"skills":["contributions/release"]}}"#,
        )
        .unwrap();
        write_skill(&plugin_root.join("contributions"), "release", "");
        write_skill(&plugin_root.join("skills"), "decoy", "");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("codex"), &context).unwrap();
        let plugin_skills = estimate.plugin_skills().collect::<Vec<_>>();
        assert_eq!(plugin_skills.len(), 1);
        assert_eq!(plugin_skills[0].name, "release");
        assert_eq!(
            plugin_skills[0].path,
            plugin_root.join("contributions/release/SKILL.md")
        );
        assert_eq!(
            plugin_skills[0].source,
            SkillSource::Plugin {
                id: "deployer@market".to_string(),
                display_name: "Deployer".to_string(),
            }
        );
    }

    #[test]
    fn codex_plugin_manifest_formats_control_skill_discovery() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let codex_home = home.join(".codex");
        let cache = codex_home.join("plugins/cache/market");
        let plugin_root = |name: &str| cache.join(name).join("1.0.0");
        fs::create_dir_all(&codex_home).unwrap();
        fs::write(
            codex_home.join("config.toml"),
            [
                "portable",
                "codex-legacy",
                "claude-legacy",
                "cursor-legacy",
                "portable-precedence",
                "legacy-precedence",
                "unrelated-root",
                "unsupported-root",
            ]
            .into_iter()
            .map(|name| format!("[plugins.\"{name}@market\"]\nenabled = true\n"))
            .collect::<String>(),
        )
        .unwrap();

        let portable = plugin_root("portable");
        fs::create_dir_all(&portable).unwrap();
        fs::write(
            portable.join("plugin.json"),
            format!(
                r#"{{"$schema":"{AGENT_PLUGIN_SCHEMA}","name":"portable","extensions":{{"com.openai":{{"interface":{{"displayName":"Portable Tools"}}}}}}}}"#
            ),
        )
        .unwrap();
        write_skill(&portable.join("skills"), "portable-direct", "");
        write_skill(&portable.join("skills/category"), "portable-nested", "");

        for (plugin, manifest) in [
            ("codex-legacy", ".codex-plugin/plugin.json"),
            ("claude-legacy", ".claude-plugin/plugin.json"),
            ("cursor-legacy", ".cursor-plugin/plugin.json"),
        ] {
            let root = plugin_root(plugin);
            fs::create_dir_all(root.join(Path::new(manifest).parent().unwrap())).unwrap();
            fs::write(root.join(manifest), format!(r#"{{"name":"{plugin}"}}"#)).unwrap();
            write_skill(
                &root.join("skills/category"),
                &format!("{plugin}-nested"),
                "",
            );
        }

        let portable_precedence = plugin_root("portable-precedence");
        fs::create_dir_all(portable_precedence.join(".codex-plugin")).unwrap();
        fs::write(
            portable_precedence.join("plugin.json"),
            format!(r#"{{"$schema":"{AGENT_PLUGIN_SCHEMA}","name":"portable-precedence"}}"#),
        )
        .unwrap();
        fs::write(
            portable_precedence.join(".codex-plugin/plugin.json"),
            r#"{"name":"legacy-decoy","skills":"legacy-skills"}"#,
        )
        .unwrap();
        write_skill(
            &portable_precedence.join("skills"),
            "portable-precedence-direct",
            "",
        );
        write_skill(
            &portable_precedence.join("legacy-skills"),
            "portable-precedence-decoy",
            "",
        );

        let legacy_precedence = plugin_root("legacy-precedence");
        fs::create_dir_all(legacy_precedence.join(".codex-plugin")).unwrap();
        fs::create_dir_all(legacy_precedence.join(".claude-plugin")).unwrap();
        fs::write(
            legacy_precedence.join(".codex-plugin/plugin.json"),
            r#"{"name":"codex-first","skills":"codex-skills"}"#,
        )
        .unwrap();
        fs::write(
            legacy_precedence.join(".claude-plugin/plugin.json"),
            r#"{"name":"claude-second","skills":"claude-skills"}"#,
        )
        .unwrap();
        write_skill(
            &legacy_precedence.join("codex-skills/category"),
            "legacy-precedence-codex",
            "",
        );
        write_skill(
            &legacy_precedence.join("claude-skills/category"),
            "legacy-precedence-claude",
            "",
        );

        let unrelated_root = plugin_root("unrelated-root");
        fs::create_dir_all(unrelated_root.join(".claude-plugin")).unwrap();
        fs::write(
            unrelated_root.join("plugin.json"),
            r#"{"name":"unrelated-package"}"#,
        )
        .unwrap();
        fs::write(
            unrelated_root.join(".claude-plugin/plugin.json"),
            r#"{"name":"unrelated-root"}"#,
        )
        .unwrap();
        write_skill(
            &unrelated_root.join("skills/category"),
            "unrelated-root-legacy",
            "",
        );

        let unsupported_root = plugin_root("unsupported-root");
        fs::create_dir_all(unsupported_root.join(".codex-plugin")).unwrap();
        fs::write(
            unsupported_root.join("plugin.json"),
            r#"{"$schema":"https://agent-plugins.org/schemas/2.0.0/plugin.schema.json","name":"unsupported"}"#,
        )
        .unwrap();
        fs::write(
            unsupported_root.join(".codex-plugin/plugin.json"),
            r#"{"name":"unsupported-fallback"}"#,
        )
        .unwrap();
        write_skill(
            &unsupported_root.join("skills/category"),
            "unsupported-root-decoy",
            "",
        );

        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("codex"), &context).unwrap();
        let plugin_skills = estimate.plugin_skills().collect::<Vec<_>>();
        let names = plugin_skills
            .iter()
            .map(|skill| skill.name.as_str())
            .collect::<HashSet<_>>();

        for expected in [
            "portable-direct",
            "codex-legacy-nested",
            "claude-legacy-nested",
            "cursor-legacy-nested",
            "portable-precedence-direct",
            "legacy-precedence-codex",
            "unrelated-root-legacy",
        ] {
            assert!(names.contains(expected), "missing {expected}: {names:?}");
        }
        for excluded in [
            "portable-nested",
            "portable-precedence-decoy",
            "legacy-precedence-claude",
            "unsupported-root-decoy",
        ] {
            assert!(
                !names.contains(excluded),
                "unexpected {excluded}: {names:?}"
            );
        }
        assert!(plugin_skills.iter().any(|skill| {
            skill.name == "portable-direct"
                && skill.source
                    == (SkillSource::Plugin {
                        id: "portable@market".to_string(),
                        display_name: "Portable Tools".to_string(),
                    })
        }));
    }

    #[test]
    fn codex_reads_project_codex_skills_as_well_as_ancestor_agents_skills() {
        let temp = tempdir().unwrap();
        let repo = temp.path().join("repo");
        let cwd = repo.join("nested");
        fs::create_dir_all(repo.join(".git")).unwrap();
        fs::create_dir_all(&cwd).unwrap();
        write_skill(&repo.join(".codex/skills"), "codex-local", "");
        write_skill(&repo.join(".agents/skills"), "shared", "");
        let context = DiscoveryContext {
            cwd,
            home: temp.path().join("home"),
            repository_root: Some(repo),
        };

        let estimate = adapters::inspect_agent(&AgentId::from("codex"), &context).unwrap();
        assert!(
            estimate
                .skills
                .iter()
                .any(|skill| skill.name == "codex-local")
        );
        assert!(estimate.skills.iter().any(|skill| skill.name == "shared"));
    }

    #[test]
    fn project_estimates_are_derived_from_the_selected_path() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let empty_project = temp.path().join("empty-project");
        let project_with_skill = temp.path().join("project-with-skill");
        fs::create_dir_all(&empty_project).unwrap();
        fs::create_dir_all(&project_with_skill).unwrap();
        write_skill(
            &project_with_skill.join(".agents/skills"),
            "selected-project-only",
            "",
        );

        let empty = estimate_project_with_home(&empty_project, &home);
        let selected = estimate_project_with_home(&project_with_skill, &home);

        for agent in [
            AgentId::from("codex"),
            AgentId::from("opencode"),
            AgentId::from("pi"),
            AgentId::from("grok"),
        ] {
            let empty_count = empty
                .iter()
                .find(|estimate| estimate.agent == agent)
                .unwrap()
                .discovered_count;
            let selected_estimate = selected
                .iter()
                .find(|estimate| estimate.agent == agent)
                .unwrap();
            assert_eq!(selected_estimate.discovered_count, empty_count + 1);
            assert!(
                selected_estimate
                    .skills
                    .iter()
                    .any(|skill| skill.name == "selected-project-only")
            );
        }
        assert!(!empty.iter().any(|estimate| {
            AgentRegistry::global()
                .agent(estimate.agent.as_str())
                .is_some_and(|agent| agent.global_only)
        }));
        assert!(!selected.iter().any(|estimate| {
            AgentRegistry::global()
                .agent(estimate.agent.as_str())
                .is_some_and(|agent| agent.global_only)
        }));
    }

    #[test]
    fn global_estimates_do_not_include_parent_project_roots() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        fs::create_dir_all(&home).unwrap();
        write_skill(&temp.path().join(".agents/skills"), "parent-project", "");
        write_skill(&home.join(".agents/skills"), "user-skill", "");

        let estimates = estimate_project_with_home(&home, &home);
        for agent in [
            AgentId::from("codex"),
            AgentId::from("opencode"),
            AgentId::from("pi"),
            AgentId::from("omp"),
            AgentId::from("dimagent"),
        ] {
            let estimate = estimates.iter().find(|item| item.agent == agent).unwrap();
            assert!(
                estimate
                    .skills
                    .iter()
                    .any(|skill| skill.name == "user-skill")
            );
            assert!(
                !estimate
                    .skills
                    .iter()
                    .any(|skill| skill.name == "parent-project")
            );
        }
        assert_eq!(
            estimates
                .iter()
                .filter(|estimate| AgentRegistry::global()
                    .agent(estimate.agent.as_str())
                    .is_some_and(|agent| agent.global_only))
                .count(),
            0
        );
    }

    #[test]
    fn compatible_agents_scan_both_agents_and_claude_roots() {
        let temp = tempdir().unwrap();
        let repo = temp.path().join("repo");
        let home = temp.path().join("home");
        fs::create_dir_all(repo.join(".git")).unwrap();
        write_skill(&repo.join(".agents/skills"), "shared-agents", "");
        write_skill(&repo.join(".claude/skills"), "shared-claude", "");

        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        for agent in [
            AgentId::from("cursor"),
            AgentId::from("copilot"),
            AgentId::from("amp"),
        ] {
            let estimate = adapters::inspect_agent(&agent, &context).unwrap();
            assert!(
                estimate
                    .skills
                    .iter()
                    .any(|skill| skill.name == "shared-agents")
            );
            assert!(
                estimate
                    .skills
                    .iter()
                    .any(|skill| skill.name == "shared-claude")
            );
        }
    }

    #[test]
    fn cursor_deduplicates_same_named_skills_across_compatible_roots() {
        let temp = tempdir().unwrap();
        let repo = temp.path().join("repo");
        let home = temp.path().join("home");
        fs::create_dir_all(repo.join(".git")).unwrap();
        write_skill(&repo.join(".cursor/skills"), "same", "");
        write_skill(&repo.join(".agents/skills"), "same", "");
        write_skill(&repo.join(".claude/skills"), "same", "");

        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo.clone()),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("cursor"), &context).unwrap();

        assert_eq!(estimate.discovered_count, 1);
        assert_eq!(estimate.model_visible_count, 1);
        assert!(
            estimate.skills[0]
                .path
                .starts_with(repo.join(".cursor/skills"))
        );
    }

    #[test]
    fn every_effective_detector_has_a_matching_agent_badge() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let project_estimates = estimate_project_with_home(temp.path(), &home);
        let global_estimates = estimate_project_with_home(&home, &home);
        for estimate in project_estimates.into_iter().chain(global_estimates) {
            assert!(
                crate::agent_plugins::AgentRegistry::global()
                    .agents()
                    .iter()
                    .any(|agent| agent.id.as_str() == estimate.agent.as_str()),
                "missing badge for {}",
                estimate.agent.as_str()
            );
        }
    }

    #[test]
    fn disabled_codex_plugin_does_not_appear_even_when_cached() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let codex_home = home.join(".codex");
        let plugin_root = codex_home.join("plugins/cache/market/off/1.0.0");
        fs::create_dir_all(plugin_root.join(".codex-plugin")).unwrap();
        fs::write(
            codex_home.join("config.toml"),
            "[plugins.\"off@market\"]\nenabled = false\n",
        )
        .unwrap();
        fs::write(
            plugin_root.join(".codex-plugin/plugin.json"),
            r#"{"name":"Off","skills":"skills"}"#,
        )
        .unwrap();
        write_skill(&plugin_root.join("skills"), "hidden", "");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("codex"), &context).unwrap();
        assert!(!estimate.plugin_skills().any(|skill| skill.name == "hidden"));
    }

    #[test]
    fn claude_plugin_manifest_string_path_and_source_are_preserved() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let plugin_root = home.join("plugins/deployer");
        fs::create_dir_all(plugin_root.join(".claude-plugin")).unwrap();
        fs::create_dir_all(home.join(".claude")).unwrap();
        fs::create_dir_all(home.join(".claude/plugins")).unwrap();
        fs::write(
            home.join(".claude/settings.json"),
            r#"{"enabledPlugins":{"deployer@market":true}}"#,
        )
        .unwrap();
        fs::write(
            home.join(".claude/plugins/installed_plugins.json"),
            serde_json::json!({
                "plugins": {
                    "deployer@market": [{
                        "scope": "user",
                        "installPath": plugin_root,
                    }],
                },
            })
            .to_string(),
        )
        .unwrap();
        fs::write(
            plugin_root.join(".claude-plugin/plugin.json"),
            r#"{"name":"Deployer UI","skills":"contributions/release"}"#,
        )
        .unwrap();
        write_skill(&plugin_root.join("contributions"), "release", "");
        write_skill(&plugin_root.join("skills"), "decoy", "");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("claude-code"), &context).unwrap();
        let plugin_skills = estimate.plugin_skills().collect::<Vec<_>>();
        assert_eq!(plugin_skills.len(), 1);
        assert_eq!(plugin_skills[0].name, "Deployer UI:release");
        assert_eq!(plugin_skills[0].source.plugin_id(), Some("deployer@market"));
        assert_eq!(
            plugin_skills[0].source.plugin_display_name(),
            Some("Deployer UI")
        );
    }

    #[test]
    fn claude_keeps_same_named_paths_and_honors_visibility_overrides() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        write_skill(&home.join(".claude/skills"), "same", "");
        write_skill(&repo.join(".claude/skills"), "same", "");
        write_skill(
            &repo.join(".claude/skills"),
            "manual-claude",
            "disable-model-invocation: true\n",
        );
        write_skill(&repo.join(".claude/skills"), "compact", "");
        fs::create_dir_all(repo.join(".claude")).unwrap();
        fs::write(
            repo.join(".claude/settings.local.json"),
            r#"{"skillOverrides":{"compact":"name-only"}}"#,
        )
        .unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home: home.clone(),
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("claude-code"), &context).unwrap();
        assert_eq!(
            estimate
                .skills
                .iter()
                .filter(|skill| skill.name == "same")
                .count(),
            2
        );
        assert!(
            estimate
                .skills
                .iter()
                .filter(|skill| skill.name == "same")
                .any(|skill| skill.path.starts_with(&home))
        );
        assert!(
            estimate
                .skills
                .iter()
                .filter(|skill| skill.name == "same")
                .any(|skill| skill.path.starts_with(&context.cwd))
        );
        assert!(estimate.manual_only_count >= 1);
        assert!(estimate.name_only_count >= 1);
        assert_eq!(
            estimate
                .skills
                .iter()
                .find(|skill| skill.name == "manual-claude")
                .unwrap()
                .visibility,
            SkillVisibility::ManualOnly
        );
    }

    #[test]
    fn opencode_ignores_invocation_extension_but_honors_deny_permission() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        write_skill(
            &repo.join(".opencode/skills"),
            "still-visible",
            "disable-model-invocation: true\n",
        );
        write_skill(&repo.join(".opencode/skills"), "hidden", "");
        fs::write(
            repo.join("opencode.jsonc"),
            "{ // comment\n \"permission\": { \"skill\": { \"hidden\": \"deny\", }, },\n}",
        )
        .unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("opencode"), &context).unwrap();
        assert!(estimate.skills.iter().any(|skill| {
            skill.name == "still-visible" && skill.visibility == SkillVisibility::Automatic
        }));
        assert!(!estimate.skills.iter().any(|skill| skill.name == "hidden"));
    }

    #[test]
    fn opencode_uses_v2_ids_and_skills_array_sources() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        fs::create_dir_all(repo.join("team-skills")).unwrap();
        fs::write(
            repo.join("team-skills/release.md"),
            "---\nname: Release Guide\ndescription: Release workflow\nmetadata:\n  opencode:\n    autoinvoke: false\n---\nBody",
        )
        .unwrap();
        fs::write(
            repo.join("opencode.jsonc"),
            r#"{
                "skills": ["./team-skills"],
            }"#,
        )
        .unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("opencode"), &context).unwrap();
        let skill = estimate
            .skills
            .iter()
            .find(|skill| skill.name == "Release Guide")
            .unwrap();
        assert_eq!(skill.id, "release");
        assert_eq!(skill.scope, SkillScope::Repository);
        assert_eq!(skill.visibility, SkillVisibility::ManualOnly);
        assert!(
            !adapters::render_catalog(&AgentId::from("opencode"), &estimate.skills)
                .contains("<location>")
        );
    }

    #[test]
    fn opencode_v2_permissions_only_apply_skill_action_rules() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let repo = temp.path().join("repo");
        fs::create_dir_all(repo.join(".git")).unwrap();
        write_skill(&repo.join(".opencode/skills"), "keep", "");
        fs::write(
            repo.join("opencode.json"),
            r#"{
                "permissions": [
                    {"action":"edit","resource":"keep","effect":"deny"},
                    {"action":"skill","resource":"keep","effect":"deny"}
                ]
            }"#,
        )
        .unwrap();
        let context = DiscoveryContext {
            cwd: repo.clone(),
            home,
            repository_root: Some(repo),
        };
        let estimate = adapters::inspect_agent(&AgentId::from("opencode"), &context).unwrap();
        assert!(!estimate.skills.iter().any(|skill| skill.name == "keep"));
    }

    #[test]
    fn openclaw_prefers_workspace_and_groups_enabled_plugin_skills() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let workspace = temp.path().join("workspace");
        let state = home.join(".openclaw");
        fs::create_dir_all(&workspace).unwrap();
        write_skill(&workspace.join("skills"), "same", "");
        write_skill(&home.join(".agents/skills"), "same", "");
        let plugin = state.join("extensions/demo");
        fs::create_dir_all(&plugin).unwrap();
        fs::write(
            plugin.join("openclaw.plugin.json"),
            r#"{"id":"demo","name":"Demo Plugin","skills":["skills"]}"#,
        )
        .unwrap();
        write_skill(&plugin.join("skills"), "from-plugin", "");
        fs::create_dir_all(&state).unwrap();
        fs::write(
            state.join("openclaw.json"),
            r#"{"plugins":{"enabled":true}}"#,
        )
        .unwrap();
        let context = DiscoveryContext {
            cwd: workspace.clone(),
            home,
            repository_root: None,
        };

        let estimate = adapters::inspect_agent(&AgentId::from("openclaw"), &context).unwrap();
        assert_eq!(
            estimate
                .skills
                .iter()
                .filter(|skill| skill.name == "same")
                .count(),
            1
        );
        assert!(
            estimate
                .skills
                .iter()
                .find(|skill| skill.name == "same")
                .unwrap()
                .path
                .starts_with(workspace)
        );
        let plugin_skill = estimate
            .plugin_skills()
            .find(|skill| skill.name == "from-plugin")
            .unwrap();
        assert_eq!(plugin_skill.source.plugin_id(), Some("demo"));
    }

    #[test]
    fn hermes_uses_home_and_explicit_external_dirs_only() {
        let temp = tempdir().unwrap();
        let home = temp.path().join("home");
        let hermes = home.join(".hermes");
        let project = temp.path().join("project");
        write_skill(&hermes.join("skills"), "local", "");
        write_skill(&hermes.join("shared"), "external", "");
        write_skill(&project.join(".agents/skills"), "not-implicit", "");
        fs::write(
            hermes.join("config.yaml"),
            "skills:\n  external_dirs:\n    - shared\n",
        )
        .unwrap();
        let context = DiscoveryContext {
            cwd: project,
            home,
            repository_root: None,
        };

        let estimate = adapters::inspect_agent(&AgentId::from("hermes"), &context).unwrap();
        assert!(estimate.skills.iter().any(|skill| skill.name == "local"));
        assert!(estimate.skills.iter().any(|skill| skill.name == "external"));
        assert!(
            !estimate
                .skills
                .iter()
                .any(|skill| skill.name == "not-implicit")
        );
        assert!(
            !adapters::render_catalog(&AgentId::from("hermes"), &estimate.skills)
                .contains("SKILL.md")
        );
    }
}

#[cfg(test)]
mod availability_regression_tests {
    use super::*;

    #[test]
    fn preferred_install_directories_are_discovered_in_both_scopes() {
        if std::env::var_os("KITTER_TEST_PREFERRED_ROOTS").is_none() {
            let mut command = std::process::Command::new(std::env::current_exe().unwrap());
            command.args(["--exact", "effective_skills::availability_regression_tests::preferred_install_directories_are_discovered_in_both_scopes"])
                .env("KITTER_TEST_PREFERRED_ROOTS", "1");
            for name in [
                "CODEX_HOME",
                "PI_CODING_AGENT_DIR",
                "OMP_PROFILE",
                "PI_PROFILE",
                "XDG_CONFIG_HOME",
                "GROK_HOME",
                "HERMES_HOME",
                "DIMCODE_HOME",
                "OPENCLAW_STATE_DIR",
                "CLAWDBOT_STATE_DIR",
                "OPENCLAW_CONFIG_PATH",
            ] {
                command.env_remove(name);
            }
            assert!(command.status().unwrap().success());
            return;
        }
        let temp = tempfile::tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        fs::create_dir_all(project.join(".git")).unwrap();
        fs::create_dir_all(home.join(".hermes")).unwrap();
        fs::write(
            home.join(".hermes/config.yaml"),
            format!(
                "skills:\n  trusted_project_dirs: [{}]\n",
                serde_json::to_string(&project.canonicalize().unwrap()).unwrap()
            ),
        )
        .unwrap();
        for global in [false, true] {
            let cwd = if global { &home } else { &project };
            for agent in crate::agent_plugins::AgentRegistry::global().agents() {
                let root = if global {
                    agent.global_dir(&home)
                } else {
                    agent.project_root(&project, &home)
                }
                .unwrap_or_else(|| {
                    panic!("missing preferred directory: {} global={global}", agent.id)
                });
                let readers = agents_reading_root_with_home(cwd, &home, &root);
                assert!(
                    readers.contains(&agent.id),
                    "unreadable default: {} {} global={global}",
                    agent.id,
                    root.display()
                );
                let skill = root.join(format!("preferred-{}-{global}", agent.id));
                fs::create_dir_all(&skill).unwrap();
                fs::write(skill.join("SKILL.md"), format!("---\nname: preferred-{}-{global}\ndescription: Check preferred installation path\n---\nInstructions\n", agent.id)).unwrap();
                let estimates = estimate_project_with_home(cwd, &home);
                let estimate = estimates
                    .iter()
                    .find(|estimate| estimate.agent == agent.id)
                    .unwrap();
                assert!(
                    estimate
                        .skills
                        .iter()
                        .any(|entry| entry.path.canonicalize().ok()
                            == skill.join("SKILL.md").canonicalize().ok()),
                    "installed skill missing: {} global={global}",
                    agent.id
                );
            }
        }
        let nested = project.join("src/nested");
        fs::create_dir_all(&nested).unwrap();
        let target = crate::InstallTarget::from("hermes");
        assert_eq!(
            target.project_root(&nested, &home),
            Some(project.join(".hermes/skills"))
        );
        assert_eq!(
            target.project_root(&temp.path().join("outside"), &home),
            None
        );
        for (cwd, global) in [(&project, false), (&home, true)] {
            let readers = agents_reading_root_with_home(cwd, &home, &cwd.join(".agents/skills"));
            for id in ["amp", "dimagent"] {
                assert!(readers.iter().any(|agent| agent.as_str() == id));
            }
            for id in ["antigravity", "trae"] {
                assert_eq!(readers.iter().any(|agent| agent.as_str() == id), !global);
            }
            assert!(!readers.iter().any(|agent| agent.as_str() == "claude-code"));
        }
    }

    #[test]
    fn readers_and_discovery_agree_on_project_global_and_settings() {
        // Provider settings and environment overrides must not touch the real profile.
        if std::env::var_os("KITTER_TEST_PATH_READERS").is_none() {
            let mut command = std::process::Command::new(std::env::current_exe().unwrap());
            command.args(["--exact", "effective_skills::availability_regression_tests::readers_and_discovery_agree_on_project_global_and_settings"])
                .env("KITTER_TEST_PATH_READERS", "1");
            for name in [
                "CODEX_HOME",
                "PI_CODING_AGENT_DIR",
                "OMP_PROFILE",
                "PI_PROFILE",
                "XDG_CONFIG_HOME",
            ] {
                command.env_remove(name);
            }
            assert!(command.status().unwrap().success());
            return;
        }
        let temp = tempfile::tempdir().unwrap();
        let home = temp.path().join("home");
        let project = temp.path().join("project");
        fs::create_dir_all(project.join(".git")).unwrap();
        let project_root = project.join(".agent/skills");
        let global_root = home.join(".gemini/config/skills");
        for root in [&project_root, &global_root] {
            fs::create_dir_all(root.join("write-swift")).unwrap();
            fs::write(
                root.join("write-swift/SKILL.md"),
                "---\nname: write-swift\ndescription: Write Swift code\n---\nSwift instructions\n",
            )
            .unwrap();
        }
        let has = |ids: &[AgentId], agent: &str| ids.iter().any(|id| id.as_str() == agent);
        let discovered = |cwd: &Path, file: &Path, agent: &str| {
            estimate_project_with_home(cwd, &home)
                .iter()
                .find(|estimate| estimate.agent.as_str() == agent)
                .is_some_and(|estimate| {
                    estimate
                        .skills
                        .iter()
                        .any(|skill| skill.path.canonicalize().ok() == file.canonicalize().ok())
                })
        };
        let readers = agents_reading_root_with_home(&project, &home, &project_root);
        for agent in ["antigravity", "omp", "droid"] {
            assert!(has(&readers, agent), "project reader: {agent}");
            assert!(discovered(
                &project,
                &project_root.join("write-swift/SKILL.md"),
                agent
            ));
        }
        let readers = agents_reading_root_with_home(&home, &home, &global_root);
        assert!(has(&readers, "antigravity"));
        assert!(discovered(
            &home,
            &global_root.join("write-swift/SKILL.md"),
            "antigravity"
        ));
        for agent in ["omp", "droid"] {
            assert!(!has(&readers, agent), "unexpected global reader: {agent}");
            assert!(!discovered(
                &home,
                &global_root.join("write-swift/SKILL.md"),
                agent
            ));
        }
        fs::create_dir_all(home.join(".omp/agent")).unwrap();
        fs::write(
            home.join(".omp/agent/settings.json"),
            r#"{"skills":{"enabled":false}}"#,
        )
        .unwrap();
        assert!(!has(
            &agents_reading_root_with_home(&project, &home, &project_root),
            "omp"
        ));
        assert!(!discovered(
            &project,
            &project_root.join("write-swift/SKILL.md"),
            "omp"
        ));
    }
}
