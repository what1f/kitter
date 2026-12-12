# Kitter v2 Architecture & Engineering Constraints

> 本文件是 Kitter v2（全量 Go + MyGO 1.0 Native UI + moejs）的工程宪章。所有人类贡献者与 Agent 必须无条件遵守；硬性边界由 `go test ./internal/archtest` 自动校验。

## 1. 六层单向依赖架构

```text
cmd/kitter (独立 CLI，零 MyGO 依赖) ─────────────────────┐
cmd/kitter-desktop ──► ui/shell ──► ui/features/* ──► app ──► core ──► ext ──► platform ──► domain
                            │            │                     │        │
                            └────────────┴──► ui/kit ──► ui/ds ┴────────┘
                                                              (横向共享: internal/i18n)
```

| 层级 | 包路径 | 唯一职责 | 严禁出现 |
| --- | --- | --- | --- |
| **L1 Domain** | `internal/domain` | 纯实体、值对象、ID、错误码、JSON 持久化模型、端口接口 | 任何 `internal/*` 导入、OS I/O、第三方框架 |
| **L2 Platform** | `internal/platform` | OS 原语（symlink/junction、`KITTER_USER_HOME`、默认数据目录、原子写、临时目录修复、git 执行器） | 业务规则、UI 逻辑 |
| **L3 Extension** | `internal/ext/{jsrt,agent,theme}` | `moejs` 沙箱池、Agent 插件注册与 Hook 执行、Theme 包解析继承与校验 | 业务编排、MyGO 渲染 |
| **L4 Core** | `internal/core/*` | CLI 与 Desktop 共享的全部业务用例（`config`/`library`/`source`/`project`/`preset`/`effective`/`adoption`/`updater`） | `mygo`、`internal/app`、`internal/ui`、具体 Agent ID 硬编码 |
| **L5 App** | `internal/app` | 桌面端状态编排（Store、MyGO Signals、异步任务调度、取消令牌、全局通知/弹窗状态） | 视觉组件、样式属性、直接文件 I/O（必须调 `core`） |
| **L6 UI** | `internal/ui/{ds,kit,shell,features}` | 设计系统、唯一基础组件库、窗口外壳、4 个隔离的业务页面 | 业务文件 I/O、跨 feature 互引、页面裸写样式或裸建视觉控件 |

### 独立二进制边界
- `cmd/kitter`：独立 CLI，只依赖 `domain` + `platform` + `ext` + `core` + `i18n`，**绝不允许引入 `github.com/egoist/mygo`**。
- `cmd/kitter-desktop`：桌面主程序，装配 `core` + `app` + `ui/shell`。
- `cmd/kitter-gallery`：开发期组件画廊，只依赖 `ui/ds` + `ui/kit` + `ext/theme`，用于逐主题验收全部基础组件。

---

## 2. 扩展边界铁律（禁止侵入主逻辑）

主逻辑（`internal/core`、`internal/app`、`internal/ui`）必须保持彻底的 **Agent-Agnostic** 与 **Theme-Agnostic**：

1. **Agent 扩展（`resources/agents/*.js` + 用户插件）独占：**
   - Agent 标识、名称、别名（`aliases`）、图标、项目/全局安装路径、全局指令路径（`instructions.global`）。
   - 生效 Skill 发现根路径（`roots`）、内置技能（`builtins`）、过滤/改写（`filter`/`resolve`）、Catalog 渲染与 Token 计算输入。
   - **纳管排除规则（`adoption.ignoreDirs`）**：禁止在 `core/adoption` 硬编码 `.claude/.codex/.opencode/.pi/.omp` 等插件目录。
   - **触发模式写回适配（`trigger`）**：核心仅处理标准 `SKILL.md` 的 `disable-model-invocation` 并提供 YAML 读写原语；具体 Agent 额外字段或附加文件（如 `agents/openai.yaml`、`metadata["opencode/autoinvoke"]`）一律由 Agent 插件声明。
   - **正交扫描参数**：`core/effective` 仅提供正交扫描选项（`mode`、`includeHidden`、`respectIgnore`、`includeRoot`、`limits`）；不接受带具体 Agent 名的策略枚举（旧 `dimRecursive`/`piIgnored` 仅在 `prelude.js` 内作为语法糖展开）。
2. **Theme 扩展（`resources/themes/*.json` + 用户主题包）独占：**
   - 全部颜色、12 类表面材质（`window`/`sidebar`/`content`/`column`/`pane`/`popover`/`dialog`/`control`/`state`/`primary`/`field`/`well`，含 fill/gradient/border/shadows/glass/texture/frame）、圆角、字号、间距、字体、可替换 UI 图标。
   - 严禁在 `ui/kit` 或 `ui/features` 中出现按主题 ID 分支的条件判断（如 `if skin.ID == "solid_glass"`）。

---

## 3. 设计系统（`internal/ui/ds`）与唯一基础组件库（`internal/ui/kit`）

### 设计系统 `internal/ui/ds`
- 将 `ext/theme.ResolvedTheme` 编译为双产物：
  1. 标准 `*mygo/ui.Theme`（驱动 MyGO 原生焦点环、滚动条、系统高对比度与文本缩放偏好）；
  2. `*ds.ResolvedSkin`（通过根 `ui.Signal[*ds.ResolvedSkin]` 广播，支持设置页零重启热切换与 `ui.Themed` 并排实时预览）。
- 统一表面管线 `ds.ApplySurface(el, ds.MaterialPane)`：
  - 纯色/渐变/边框/内外阴影 → `Element.BaseStyle`；
  - `glass` → `mygo/plugins/glass`（系统 `ReduceTransparency` 时自动退化为不透明表面）；
  - `texture`（平铺贴图）/ `frame`（九宫格边框）→ `Element.Draw` + `Element.Cache()`（GPU 位图缓存）。
- 双轨图标规范：
  - UI 功能图标走 `kit.Icon(ds.IconName)`，保持中性克制单色，支持主题包 `icons/` 覆盖；
  - 第三方品牌图标走 `kit.AgentMark(agent, size)`，**必须保留官方原色 SVG**，并按视觉体量光学校正。

### 唯一基础组件库 `internal/ui/kit`
- 所有可视化控件（按钮、输入、选择、开关、卡片、虚拟列表、弹窗、Popover、菜单、状态色点、Chip、表单域）**必须**定义在 `internal/ui/kit` 并通过 `ds` 消费主题材质。
- `ui/features/*` 与 `ui/shell` **只允许**：
  - 使用布局容器 `ui.Row` / `ui.Column` / `ui.Box` / `ui.Show` / `ui.For` / `ui.Dynamic`；
  - 使用纯布局属性 `s.Width` / `s.Height` / `s.MinWidth` / `s.MaxWidth` / `s.MinHeight` / `s.MaxHeight` / `s.Grow` / `s.Shrink` / `s.Gap` / `s.Padding` / `s.Margin` / `s.Align` / `s.Justify` / `s.Direction` / `s.Wrap` / `s.Position` / `s.Top` / `s.Right` / `s.Bottom` / `s.Left` / `s.Overflow`；
  - 调用 `kit.*` 渲染全部交互与视觉元素。
- **严禁**在 `ui/features/*` 或 `ui/shell` 中直接调用颜色/圆角/边框/阴影/字号属性或直接实例化 MyGO 原生视觉控件（`ui.Button` / `ui.TextInput` / `ui.Select` / `ui.Checkbox` / `ui.Switch` 等）。

---

## 4. MyGO 1.0 Native UI 与文案铁律

1. **Retained Tree + Signals**：View 函数只构建一次；动态内容用 `ui.NewSignal` / `ui.NewMemo` / `s.When` / `ui.Show` / `ui.For`。
2. **主线程零阻塞**：后台 I/O 必须在 goroutine 执行，通过 `c := ui.Current(); c.Post(...)` 回到主线程更新 Signal，并在 `ui.OnCleanup` 取消 `context.Context`。
3. **长列表强制虚拟化**：所有集合页面使用 `kit.VirtualList` / `kit.VirtualTable`（底层 `ui.List` / `ui.Table`），禁止在普通 `ScrollView` 内塞 `ui.For`。
4. **声明式交互态**：悬停/按压/聚焦/组悬停一律用 `s.Hover` / `s.Pressed` / `s.FocusVisible` / `Element.Group()` + `s.GroupHover`。
5. **UI 文案与 i18n 铁律**：
   - 所有可见文案走 `i18n.T(...)`，禁止硬编码；
   - 状态只用 `kit.StatusDot` 或图标，禁止写「在线」「离线」文字标签或状态横幅；
   - 禁止用 `·` 拼接文案；禁止无决策价值的数量统计；禁止暴露系统内部机制词汇；
   - 偏爱 1px 实线细边框（禁用虚线框）、同心圆角、单卡片留白排版。

---

## 5. 自动化门禁清单（CI 必过）

运行 `go test ./internal/archtest` 与 `go tool mygo vet ./...` 强制校验：

1. **分层依赖红线**：校验第 1 节全部禁止导入规则。
2. **设计系统防旁路红线**：扫描 `internal/ui/features/...` 与 `internal/ui/shell/...` AST，拦截裸色/裸视觉样式与绕过 `kit` 的原生控件实例化。
3. **零 Agent 硬编码红线**：扫描 `internal/core/...`、`internal/app/...`、`internal/ui/...` 非测试源码，禁止出现内置 Agent ID 字面量。
4. **单文件体量红线**：`internal/` 非测试 Go 文件软上限 350 行、硬上限 500 行。
5. **测试哲学**：不写脆弱单元测试；只维护 `internal/archtest` + `e2e/` 核心业务端到端测试。
