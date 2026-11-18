export type Lang = 'zh' | 'en';

const zh = {
  htmlLang: 'zh-CN',
  meta: {
    title: 'Kitter：集中管理 Agent Skills',
    description: '开源的桌面应用与命令行。集中管理 Agent Skills，按项目分配，查看每个 Agent 的加载情况与 token 占用。',
  },
  nav: { github: 'GitHub', download: '下载', switchTo: 'English', switchShort: 'EN', home: 'Kitter 首页', theme: '切换深浅色', changelog: '更新日志' },
  hero: {
    title: ['Agent Skills，', '集中管理。'],
    lede: '按项目分配 Skill，看清每个 Agent 加载的内容与 token 占用。',
    traits: ['Rust 原生构建', '无 WebView 无 Electron', '安装包 12 MB', '内存占用 80 MB'],
  },
  flow: {
    title: ['多个来源，', '按需分发。'],
    lede: '从 GitHub、skills.sh、Claude 插件或本地文件夹添加 Skill，也可以接管已有的安装，再装进项目或用户目录。',
    sources: { local: '本地文件夹', github: 'GitHub', skills: 'skills.sh', plugin: 'Claude 插件', existing: '已有安装' },
    user: '用户目录',
  },
  shots: {
    title: ['界面克制，', '只留真正需要的。'],
    lede: '没有市场弹窗、复杂角标和冗余面板，日常工作流只有这三页。',
    project: '项目',
    library: 'Skill',
    install: '安装',
  },
  drift: {
    title: ['一份源文件，', '所有项目同步。'],
    lede: '修改 Skill 后，引用它的项目随之更新。',
  },
  effective: {
    title: ['每个 Agent，', '加载了什么。'],
    lede: '汇总项目、上级目录、用户目录与插件中的 Skill，按 Agent 列出数量与 token 占用。',
    unit: 'tokens',
    skills: '个 Skill',
  },
  presets: {
    title: ['常用配置，', '存为预设。'],
    lede: '一组 Skill 加上 AGENTS.md 规则，一次装进项目，修改后同步更新。',
    file: [
      { t: '# kitter', k: 'h' },
      { t: '', k: 'n' },
      { t: '发版前先跑 just check。', k: 'n' },
      { t: '', k: 'n' },
      { t: '<!-- kitter:preset:frontend -->', k: 'm' },
      { t: '使用 pnpm，不用 npm', k: 'b' },
      { t: '组件放在 src/components', k: 'b' },
      { t: '提交前运行 pnpm check', k: 'b' },
      { t: '<!-- /kitter:preset:frontend -->', k: 'm' },
    ],
  },
  agents: {
    title: ['主流 Agent，', '内置支持。'],
    yours: '你的 Agent',
    lede: ['Claude Code、Codex、Cursor 等可直接使用。其他 Agent 可通过 ', 'JS 插件', ' 接入。'],
  },
  open: {
    title: '开源，原生，本地运行。',
    lede: '基于 Rust 与 GPUI 构建，提供桌面应用与命令行。Apache-2.0 协议。',
    stats: [
      { value: '11.7 MB', label: 'macOS 安装包' },
      { value: '~80 MB', label: '日常内存占用' },
      { value: '0', label: 'WebView 进程' },
    ],
    star: '在 GitHub 上 Star',
    download: '下载',
  },
  changelog: { title: '更新日志', meta: 'Kitter 更新日志', description: 'Kitter 桌面应用与命令行每个版本的变化。' },
  downloadPage: {
    title: '下载 Kitter',
    metaTitle: '下载 Kitter',
    metaDescription: '下载 Kitter 桌面应用与独立命令行，支持 macOS、Windows 和 Linux。',
    subMac: 'macOS 13 及以上',
    subWindows: 'Windows x64',
    subLinux: 'Linux x64',
    cta: '下载桌面版',
    cliCopy: '复制 CLI 安装命令',
    cliCopied: '已复制命令',
    osMac: 'macOS',
    osWindows: 'Windows',
    osLinux: 'Linux',
    archArm: 'Apple Silicon',
    archIntel: 'Intel',
    archX64: 'x64',
    choosePlatform: '选择操作系统与架构',
    changelogLink: '更新日志',
    releasesLink: 'GitHub Releases',
  },
  scopes: { project: '项目', parent: '上级目录', user: '用户级', plugin: '插件' },
};

type Dict = typeof zh;

const en: Dict = {
  htmlLang: 'en',
  meta: {
    title: 'Kitter: manage agent skills in one place',
    description: 'An open-source desktop app and CLI. Manage agent skills in one place, assign them per project, and see what each agent loads and what it costs in tokens.',
  },
  nav: { github: 'GitHub', download: 'Download', switchTo: '中文', switchShort: '中', home: 'Kitter home', theme: 'Toggle dark mode', changelog: 'Changelog' },
  hero: {
    title: ['Agent skills,', 'in one place.'],
    lede: 'Assign skills per project. See what each agent loads and what it costs in tokens.',
    traits: ['Native Rust', 'No WebView or Electron', '12 MB installer', '80 MB memory'],
  },
  flow: {
    title: ['Many sources.', 'Installed where needed.'],
    lede: 'Add skills from GitHub, skills.sh, Claude plugins or a local folder, or adopt ones already installed. Then put them in projects or your user directory.',
    sources: { local: 'Local folder', github: 'GitHub', skills: 'skills.sh', plugin: 'Claude plugins', existing: 'Existing installs' },
    user: 'User directory',
  },
  shots: {
    title: ['Calm UI.', 'Nothing extra.'],
    lede: 'No marketplace clutter or bloated toolbars. Everything fits into three clean views.',
    project: 'Projects',
    library: 'Skills',
    install: 'Install',
  },
  drift: {
    title: ['One source.', 'Every project in sync.'],
    lede: 'Edit a skill and every project that uses it updates.',
  },
  effective: {
    title: ['What each agent', 'actually loads.'],
    lede: 'Skills from the project, parent folders, user directory and plugins, listed per agent with their token cost.',
    unit: 'tokens',
    skills: 'skills',
  },
  presets: {
    title: ['Save your setup', 'as a preset.'],
    lede: 'Bundle skills and AGENTS.md instructions into a preset and install it in any project. When the preset changes, sync it.',
    file: [
      { t: '# kitter', k: 'h' },
      { t: '', k: 'n' },
      { t: 'Run just check before every release.', k: 'n' },
      { t: '', k: 'n' },
      { t: '<!-- kitter:preset:frontend -->', k: 'm' },
      { t: 'Use pnpm, not npm', k: 'b' },
      { t: 'Components live in src/components', k: 'b' },
      { t: 'Run pnpm check before committing', k: 'b' },
      { t: '<!-- /kitter:preset:frontend -->', k: 'm' },
    ],
  },
  agents: {
    title: ['Built-in support for', 'major agents.'],
    yours: 'Your agent',
    lede: ['Claude Code, Codex, Cursor and others work directly. Connect any other agent with a ', 'JS plugin', '.'],
  },
  open: {
    title: 'Open source. Native. Runs locally.',
    lede: 'Built with Rust and GPUI. Desktop app and CLI. Apache-2.0.',
    stats: [
      { value: '11.7 MB', label: 'macOS installer' },
      { value: '~80 MB', label: 'Everyday memory' },
      { value: '0', label: 'WebView processes' },
    ],
    star: 'Star on GitHub',
    download: 'Download',
  },
  changelog: { title: 'Changelog', meta: 'Kitter changelog', description: 'What changed in each release of the Kitter desktop app and CLI.' },
  downloadPage: {
    title: 'Download Kitter',
    metaTitle: 'Download Kitter',
    metaDescription: 'Download the Kitter desktop app and standalone CLI for macOS, Windows, and Linux.',
    subMac: 'macOS 13 or later',
    subWindows: 'Windows x64',
    subLinux: 'Linux x64',
    cta: 'Download Desktop',
    cliCopy: 'Copy CLI install command',
    cliCopied: 'Copied command',
    osMac: 'macOS',
    osWindows: 'Windows',
    osLinux: 'Linux',
    archArm: 'Apple Silicon',
    archIntel: 'Intel',
    archX64: 'x64',
    choosePlatform: 'Select platform and architecture',
    changelogLink: 'Changelog',
    releasesLink: 'GitHub Releases',
  },
  scopes: { project: 'Project', parent: 'Parent folders', user: 'User', plugin: 'Plugins' },
};

export const dicts: Record<Lang, Dict> = { zh, en };
export type Page = '' | 'changelog' | 'download';
export const pathFor = (lang: Lang, page: Page = '') => (lang === 'en' ? '/' : '/zh/') + (page ? `${page}/` : '');

/* Illustrative project for the effective-skills panel. */
type Scope = 'project' | 'parent' | 'user' | 'plugin';
const pool: Record<string, { scope: Scope; tokens: number }> = {
  'code-review': { scope: 'project', tokens: 112 },
  'frontend-design': { scope: 'project', tokens: 148 },
  'release-notes': { scope: 'project', tokens: 96 },
  'writing-for-agents': { scope: 'parent', tokens: 86 },
  'ui-review': { scope: 'user', tokens: 64 },
  defuddle: { scope: 'user', tokens: 41 },
  imagegen: { scope: 'user', tokens: 73 },
  'ego-browser': { scope: 'user', tokens: 188 },
  'agent-browser': { scope: 'user', tokens: 342 },
  slides: { scope: 'user', tokens: 268 },
  'skill-creator': { scope: 'plugin', tokens: 97 },
  'deep-research': { scope: 'plugin', tokens: 214 },
  pdf: { scope: 'plugin', tokens: 132 },
  docx: { scope: 'plugin', tokens: 156 },
};
const pick = (names: string[]) => names.map((name) => ({ name, ...pool[name] }));
export const project = { name: 'kitter', path: '~/projects/kitter' };
export const loads = [
  { id: 'claude', name: 'Claude Code', skills: pick(['code-review', 'frontend-design', 'release-notes', 'writing-for-agents', 'ui-review', 'defuddle', 'skill-creator', 'deep-research', 'pdf', 'docx']) },
  { id: 'codex', name: 'Codex', skills: pick(['code-review', 'frontend-design', 'release-notes', 'writing-for-agents', 'ui-review', 'imagegen', 'ego-browser']) },
  { id: 'cursor', name: 'Cursor', skills: pick(['code-review', 'frontend-design', 'release-notes', 'writing-for-agents']) },
  { id: 'opencode', name: 'OpenCode', skills: pick(['code-review', 'frontend-design', 'release-notes', 'writing-for-agents', 'ui-review', 'defuddle', 'imagegen', 'ego-browser', 'agent-browser', 'slides', 'skill-creator', 'deep-research', 'pdf', 'docx']) },
  { id: 'antigravity', name: 'Antigravity', skills: pick(['code-review', 'frontend-design', 'ui-review', 'ego-browser']) },
  { id: 'pi', name: 'Pi', skills: pick(['code-review', 'frontend-design', 'release-notes', 'imagegen']) },
];
/* Same thresholds as the app: above this a context starts to feel heavy. */
export const TOKEN_WARNING = 2000;
