# Working in DysonSphereBox

## Scope and authoritative guidance

This directory is the Go module and Wails application root (`develop/client` in the surrounding workspace). Run root commands here, not in a parent DysonSphereBox directory. The application is a Windows desktop companion for Dyson Sphere Program: BepInEx/mod installation, Nebula headless servers, blueprint tools, local resource management, configuration, logs, and self-updates.

Read [.codex/skills/dyson-sphere-box-project/SKILL.md](.codex/skills/dyson-sphere-box-project/SKILL.md) before changing code; its [project standards](.codex/skills/dyson-sphere-box-project/references/project-standards.md) and [Agent & game bridge architecture standard](.codex/skills/dyson-sphere-box-project/references/agent-architecture.md) contain detailed architecture, directory DAG, and UI policy. Use current source/configuration to establish implementation details.

## Commands and verification

The current `go.mod` declares **Go 1.25.0** and **Wails v2.17.0**. Development requires Node/npm, Wails CLI v2, and Windows WebView2. Wails uses `frontend/package.json` and `frontend/package-lock.json`.

| Working directory | Command | Purpose |
| --- | --- | --- |
| Application root | `wails doctor` | Check desktop development prerequisites |
| `frontend` | `npm install` | Install dependencies; also configured as Wails' install command |
| Application root | `wails dev` | Run the desktop host and Vite watcher together |
| `frontend` | `npm run dev` | Run Vite alone; does not supply the desktop Go/runtime bridge |
| `frontend` | `npm run build` | Build the main window and embedded pet page, then run `vue-tsc --noEmit` with fresh declarations |
| Application root | `go generate ./agent/tools` | Regenerate `agent/tools/zz_tools.gen.go` after `@MCP:*` or adapter changes |
| Application root | `wails generate module` | Regenerate bindings after bound method/signature changes |
| Application root | `go mod tidy -diff` | Verify `go.mod` / `go.sum` have zero unused dependencies |
| Application root | `go vet ./...` | Run static analysis across all backend packages |
| Application root | `go build ./...` | Compile backend packages |
| Application root | `wails build` | Build packaged desktop application; build assets live under `build/` |
| `frontend` | `npm run preview` | Preview built frontend assets |

`assets_embed.go` embeds `all:frontend/dist`. `app.go` embeds `app.db`. On a clean checkout, build the frontend before a standalone Go build; `frontend/dist` is ignored and must exist for Go embedding. For binding changes, regenerate the bridge and run the frontend build against the new types as well as the Go build.

Verify changes with `go generate ./agent/tools` (when tools/annotations change), `wails generate module` (when bindings change), `go mod tidy -diff`, `go vet ./...`, `go build ./...`, frontend typecheck/build (`npm run build`), and desktop verification via `wails dev` when needed. During major refactors, targeted unit/race tests may be used for phase verification and then cleaned up once the phase passes so the repository retains zero stale `*_test` files, unused fixtures, or test-only production hooks. Do not report builds as automated behavioral tests. No Markdown validation command is configured.

Windows release scripts live in `deploy/build.bat` and `deploy/package-release.ps1`. `core.Version` is the build-time version injection target (`-X DysonSphereBox/core.Version=...`) and defaults to `v0.0.0`. See the README for release assets and `checksums.txt`.

## Backend architecture and wiring

The principal call path is:

```text
Vue page/composable -> generated Wails binding -> bound service method
                    -> helper / model / core -> filesystem, SQLite, HTTP, processes
Go progress event -> Wails runtime listener -> Vue state
```

- `main.go` configures the frameless desktop window, assets and file drops. `enter.go` supplies the same `App` and registered services to the desktop and binding entry points.
- `app.go` owns Wails lifecycle/runtime glue and the game directory dialog. Startup sets the runtime context, loads the request catalog, initializes the database and clients, starts display, persistent `gamebridge.DefaultManager()`, pet overlay/surface wiring, and Agent runtime, then coordinates notifications, diagnostics, recovery and local resource sync. Shutdown stops Agent/write-behind producers, stops the game bridge and pet host before closing the database. Preserve this initialization and teardown order.
- `service/enter.go` aggregates the registered domain service groups. A new bound service needs registration in its domain's `enter.go` and aggregation here if it introduces a domain. Constructors/registration must not require the database before startup.
- `model/enter.go` similarly aggregates domain models (including `agent/model.ModelGroup`) for `AutoMigrate`. New persistence models must be registered in their domain and, for new domains, the root registry. Merely declaring a model does not migrate it.

### Responsibility boundaries

| Directory | Responsibility |
| --- | --- |
| `agent/` | Cohesive top-level AI Agent subsystem (`constant`, `model`, `api`, `harness`, `plugins`, `toolkit`, `tools/<domain>`, `llm`, `runtime`, `store`, `settings`, `tasks`, `audit`, `accountai`, `dsh`, `localmodel`) |
| `service/` | Public Wails-bound business API, input validation, workflow/transaction decisions, audit decisions (`service/agent/` stays a thin Wails facade over `agent/`) |
| `helper/` | Domain implementation details and cross-service infrastructure (`helper/gamebridge/`, `helper/system/petwindow/`, queries, conversion, filesystem/archive ops, progress, logging builders) |
| `core/` | Database lifecycle, configuration accessors, shared HTTP clients, runtime context, version |
| `model/` | GORM persistence schema and global `AutoMigrate` aggregation (`model/enter.go`) |
| `apiDefinition/` | External request/response contracts, relative API paths, URL construction |
| `constant/` | Shared states, source names, stages, event names and other stable values |
| `utils/` | Reusable low-dependency utilities; no imports from `core`/`model`/`service`/`helper`/`agent` |

Project policy keeps new service files focused on structs and methods; reusable free functions belong in an existing suitable helper or utility package. Keep newly written or refactored production Go files at **≤ 350 lines** (core state machines ≤ 450 lines), and keep zero dead code, zero empty directories, and zero test-only fields or hooks in production structs. Search existing packages before creating parallel helpers. Split growing backend concerns into focused subpackages. For installation flow, inspect `helper/modDependence/engine/` and the shared contracts, layout and migration helpers under `helper/modDependence/installer/`. DTOs currently occur in service, helper/contract, and API packages; persistence models should not become a dumping ground for frontend or external DTOs.

External path templates belong in `apiDefinition/`; dynamic placeholders such as `{{UserID}}` are resolved with `utils.ResolveAPIPath` using matching exported struct fields. Keep HTTP execution and query/error policy in the calling workflow.

## Persistence, paths, and configuration traps

- Root `app.db` is an **embedded template**, not the live application database. The live file is `dyson-sphere-box.db` beside the executable, created from the template only if absent. Working-directory changes do not relocate it (`core/database_path.go`). Do not modify the template to alter a running application's settings.
- The environment library is also portable: `appData` beside the executable, not Windows `%APPDATA%` (`helper/environment/path.go`). Distinguish library copies from real game Mod, blueprint, and save directories.
- `core.InitDatabase` uses the existing pure-Go SQLite/GORM driver, one open/idle connection, DELETE journal mode, a compatibility migration, and registered-model `AutoMigrate`. Reuse `core.GLOBAL.DB`; preserve transaction handles when querying inside transactions. Complex data migrations are separate from ordinary schema registration.
- Configuration is stored by group/key through `ConfigUnit`; `Configure` holds accessors, not cached values. Important keys include `Game/StartupFilePath`, `Game/ServerArchive`, and `System/AppTheme`.
- Despite its name, `Game/StartupFilePath` stores a normalized **game directory**. `ConfigurationService.SetConfig` accepts a directory or executable path only when `dysonsphere.NormalizeDir` finds `DSPGAME.exe`. The directory picker returns an empty string on cancellation and can return an invalid raw path without persisting it; a nonempty picker result alone does not prove a valid saved configuration.
- The frontend never calls the application server directly. Account requests go Vue → Wails `AccountService` → `helper/system/account` → `core.GLOBAL.ServerClient` → server. `GLOBAL.ServerClient` is built from `System/ServerAddress` (empty means `constant/system.DefaultServerAddress`); saving that key validates a replacement client before persisting, swaps `GLOBAL.ServerClient`, and clears the account session if the effective address changed. The account token lives in the `Account/Token` config, owned by the backend and never returned to the frontend. The old `System/BaseURL` key is retired. There is no `/api` proxy in Vite or the Wails asset server.
- Environment root resolution carries `NeedConfirm`, confidence, source, and existence separately. A guessed/default path is not authorization to create or overwrite resources. Recovery only cleans known `.dsbox` temporary artifacts and designated temp directories; preserve its distinction from user files.
- State-changing workflows record operation logs through helpers. Log dimensions are `namespace`, `module`, `event`, `level`, and `type`; readable text goes in `content`, structured details in `metadata`. Do not add workflow-specific log columns for details already representable there.

## Mod installation and environment flows

`service/modDependence/marketplace.go` exposes marketplace operations; `installer.go` exposes installation, uninstall, cancellation, conflict continuation, installed identity lists, and progress snapshots. BepInEx and Nebula have separate service/helper areas. `service/environment/` separates overview, imports, blueprint and save operations, synchronization and recovery. Inspect the relevant workflow alongside `helper/environment/` before changing disk behavior.

Installation uses source-aware package keys (`<source>:...`) across DTOs, installed-state lookups, UI maps, and uninstall calls; the numeric-ID legacy installer and the private-server `official` market have been removed. Supported source values are `thunderstore` (fetched directly from thunderstore.io, never through `GLOBAL.ServerClient`) and `manual`; the manual entry is not ordinary remote pagination.

The installer progress event is `modDependence:installProgress` (defined under `constant/modDependence/install/`). `mod-operation-repository.ts` coordinates progress, snapshots and listener lifetime. The application and active pages retain their own subscriptions. Snapshots recover visible state after navigation/reload; they do not automatically restart an install. Cancellation and conflicts are special states, not ordinary failed installations. Uninstall behavior relies on tracked files and shared dependency ownership, not indiscriminate deletion of plugin directories.

## Agent subsystem, game bridge, and dual-view surfaces

All Agent internals live under the unified top-level `agent/` directory so engineers can read and extend the subsystem in one place; see [.codex/skills/dyson-sphere-box-project/references/agent-architecture.md](.codex/skills/dyson-sphere-box-project/references/agent-architecture.md) for full rules:

- **Strict internal DAG**: `agent/harness/` imports ONLY stdlib + `agent/constant` + `jsonschema/v6`. `agent/toolkit/` imports ONLY stdlib + `agent/harness`. Plugins (`agent/plugins/{boxtools,gamebridge,coordinator,companion}/`) each expose `ID`, `Deps`, `New`, `Manifest`, `Mount`, `Unmount`, are assembled exclusively in `agent/plugins/enter.go`, and NEVER import `service/`, `agent/tools/`, or sibling plugins. `agent/tools/<domain>/` adapts business services via `toolkit.Adapt`/`AdaptEmpty` and NEVER imports `service/agent/`.
- **Single-source box tool generation**: `@MCP:*` annotations live ONLY on owning business functions in `service/*` (never in `agent/tools/` or `service/agent/`). Run `go generate ./agent/tools` to regenerate `agent/tools/zz_tools.gen.go`, which `cmd/mcpgen` binds 1:1 at compile time to `agent/tools/<domain>` methods.
- **Persistent game bridge integration**: The entire application shares one `helper/gamebridge.DefaultManager()` reverse WebSocket connection. Capabilities are discovered dynamically through `opcode 2` reflection and Hello `features` negotiation (`catalog_metadata_v1`, `runtime_telemetry_v1`), receiving protocol-level `opcode 9` telemetry pushes (threat/summary/events) and degrading gracefully without background polling when optional features are not negotiated. Client code must never hardcode game capability names or patch omitted optional arrays in business payloads. Four game permission tiers (`readonly` default, `approval`, `auto`, `forbidden`) govern only game actions and never grant box write domains; pre-submit preview, `ControlEpoch`, incomplete-threat blocking, and synchronous `SubmitGameAction` persistence are unbypassable.
- **Memory-first hot sessions, coordinator & companion**: Active chat sessions and blackboards are memory-authoritative, streaming versioned `agent:sessionDelta` updates while `agent/store/writer.go` coalesces SQLite persistence asynchronously (only `SubmitGameAction` stays synchronous). `coordinator` (Fast / Global / ≤3 read-only Workers) is strictly session-scoped and stops on session switch/delete. `companion` defaults to 0-token deterministic rules and only runs optional lightweight predictions when an explicit non-managed `CompanionModel` slot is configured (never silently falls back to the main chat model).
- **Dual-view `SurfaceHub`**: Main window (Wails events) and floating pet overlay (`service/system/petoverlay/` → `helper/system/petwindow/`) share the single `AgentService` and `GameBridgeManager`. Real-time updates travel through a dedicated bounded `SurfaceQueue` (never through initial-mount `Options.Snapshot`), emit zero IPC when hidden, and enforce an action whitelist with shared backend CAS for approvals.

## Frontend contracts

- Routes are generated from `frontend/src/pages` by `unplugin-vue-router`; `router.ts` uses hash history. Add page metadata with `definePage({ meta: { layout, title, keepAlive } })`. `App.vue` chooses `main`/`blank` layouts.
- `App.vue` uses the **RouterView slot's route** for both KeepAlive decisions and component keys (`route.path` for workspace pages and `route.fullPath` elsewhere). Preserve that pairing to avoid cached/uncached component identity problems. Cached pages need activation handling when external state may have changed.
- `frontend/wailsjs/**` is generated; never hand-edit it. `frontend/src/components.d.ts` and `typed-router.d.ts` are also generated by Vite plugins.
- Naive UI template tags auto-import through `NaiveUiResolver`. Component folders form namespaces (`components/layout/rail-pet.vue` becomes `<LayoutRailPet />`). Script-side APIs still have explicit imports.
- Reusable bridge wrappers live in `frontend/src/services`; page orchestration/state lives in `composables`; pages render that state. Some composables also call generated bindings directly. Shared state such as theme and pet visibility state uses module-level refs; inspect scope before making it per-component.
- Follow Composition API, `<script setup lang="ts">`, strict TypeScript, explicit DTO/prop/event types, and existing file-local formatting. Page/component files commonly use lowercase kebab names, layouts PascalCase, and composables `use...` names. Formatting varies, so avoid unrelated rewrites.
- Use the installed Naive UI/Tailwind/SCSS stack. Project policy favors flat sections, small radii, subtle borders, and few cards. Global style tokens are in `style.scss`, Tailwind/PostCSS configuration uses `.cjs`, and Naive theme overrides are in `App.vue`.

### Blueprint and theme integration

`useThemeMode.ts` shares theme state, persists `System/AppTheme`, and updates `html[data-theme]` plus `color-scheme`. The resource detail preview is split into three layers: `components/dysonSphere/blueprint/viewer-panel.vue` renders the container and maps props/emit, `composables/useBlueprintViewer.ts` supplies Vue glue (lifecycle hooks, watchers, state refs), and `services/dysonSphere/blueprint-editor-bridge.ts` performs all `dsp-blueprint-editor` calls. The bridge imports the prebuilt ESM from its Vite asset URL on demand. Both viewers use the shared model source and compressed release assets. Icons and the decoder live under `frontend/public/blueprint/`. Type resolution relies on the hand-written companion declaration `dsp-blueprint-editor.esm.d.ts`, which TypeScript matches by file name — without it the module degrades to `any` and `vue-tsc` fails under `strict`. Note the bundled library's own README still documents a UMD `<script>` usage path that this project does not use.

The third-party preview library mutates global theme state. Preserve the bridge's theme snapshot/restore (`isolate()`) and viewer lifecycle handling; removing them can change the entire application's day/night theme. This local viewer is separate from the full tool page in `pages/dysonSphere/blueprint-generator.vue`.

### Tutorials and UI changes

Driver.js tutorial definitions live in `tutorials/registry.ts`, selectors in `tutorials/selectors.ts`, and lifecycle/state coordination in `usePageTutorial.ts`. Tutorial completion/skipping is persisted through `TutorialService` by page key **and tutorial version**. UI changes must keep selectors consistent with their targets. Read `docs/首次使用引导教程开发指导.md` before extending the tutorial system.

## Existing project conventions and further context

The project skill specifies Chinese code comments: backend responsibility/usage/boundary documentation (`职责`, `使用`, `边界`), identifier-first Go documentation comments, and Chinese frontend section/template documentation. Consult the skill for the full convention when code comments are in scope. User-facing application text is predominantly Chinese.

Read domain documentation selectively:

- `helper/modDependence/engine/README.md` covers Mod ownership, install and recovery responsibilities.
- `helper/blueprint/build/generator/README.md` covers blueprint generation. Local library parsing starts in `helper/environment/blueprint_parser.go`.
- `frontend/src/packages/dsp-blueprint-editor/lib-README.md`: bundled viewer/editor API.
- `README.md` and `frontend/README.md` cover product capabilities, source layout and development commands.

`runtime-shots/` contains screenshots and a large Edge profile; exclude it from normal source searches. Generated build output and local runtime data are not substitutes for source. Keep changes focused on the requested feature and review generated-file diffs after builds or binding generation.
