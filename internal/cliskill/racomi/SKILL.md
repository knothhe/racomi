---
name: racomi
description: Manage the user's racomi skill library, sources, presets, project and global deployments, backups, and cloud synchronization through the racomi CLI. Use when operating racomi; not for generic skill authoring or running a skill's scripts.
---

# racomi

Use `racomi` (`racomi-dev` for the Dev application). The matching desktop application must be running for library operations. If the executable is unavailable, direct the user to Settings → CLI to install it; do not change their PATH or install software implicitly. Help and this skill's installation work without the desktop app. The CLI has a separate install directory; if the command opens a desktop window instead of accepting arguments, use the absolute CLI path shown in Settings. Do not invoke an older GUI launcher as the CLI.

Run `racomi --help` and the relevant command's `--help` for the installed version's commands and parameter types. Use `--data-dir PATH` only for a user-selected profile; do not access or edit racomi's database, object files, or deployment bookkeeping directly. Commands return JSON; treat a nonzero exit status as failure. Use returned IDs and global directory keys rather than deriving them from labels.

## Library and deployment workflow

- Discover: `discover search`, `discover preview SOURCE`, or `discover preview-local PATH`. Inspect candidates and warnings. Use `skills install` with the preview ID and explicitly selected subpaths (see its `--help`); an empty choice is not permission to import everything.
- Sources: `sources list`, `show`, `save`, `refresh`, and `sync`. Refresh updates the catalog; sync updates local library content. Use the returned revision when synchronizing. Whole-source subscription is an explicit choice. Upstream removal preserves local content; do not turn it into a deletion automatically.
- Skills and presets: `skills list`, `document`, `update`, `remove`, and `presets`. Read SKILL.md as documentation; managing an imported skill does not authorize executing its scripts.
- Projects and global destinations: use `projects` or `global` to list, configure, select, plan, and apply. Selection is the union of direct skills, enabled presets, and enabled sources' installed skills. Changing a selection, preset, source, or local skill marks deployments pending and does not deploy it.

Inspect the plan before applying. Apply only the destinations in the user's request. A project selection does not disable skills loaded from global directories. Changing copy/symlink deployment mode still requires an explicit application.

For a conflict, retain the plan, explain its overwrite/remove paths, and obtain authorization for those paths unless the user has already authorized the specific overwrite. `force-apply` requires the exact reviewed plan via `--input plan.json` and `--yes`; do not generate a new plan merely to bypass a stale-plan rejection. Blocking conflicts require fixing the underlying issue. Force overwrite cannot restore the replaced files.

## Configuration and recovery

`settings get` and `settings set --input patch.json` inspect or update settings. Use `settings directories` for directory IDs, `global save-directory` for custom global destinations, and the `customProjectDirectories` settings field for project templates. Use `app` for desktop preferences and application updates. Inspect help and existing records before composing structured input; preserve unrelated fields when saving an existing record. Selection commands replace all three selection sets: supply the desired complete skills, presets, and sources arrays to avoid clearing unrelated selections.

Use `snapshots`, `backup`, and `migration` for local recovery, ZIP transfers, and skills-manager import. Restoring library data retains machine-specific targets and deployment records, clears selections, and requires reselection and manual application. It does not itself restore deployment folders.

Use `cloud` for S3/R2 configuration, connection tests, synchronization, conflict resolution, and cloud history; `r2` handles Cloudflare authorization and bucket setup. Inspect conflicts and resolve only according to the user's intended versions. Do not assume local or remote always wins. Supply credentials and encryption passphrases through `--input` from a private file or stdin (`--input -`), never command-line arguments, chat output, or committed files. Only enable automatic synchronization when requested.

## Updating this skill

`racomi skill status` reports this integration's installation. `skill install` and `skill update` explicitly install or refresh the skill embedded in the current CLI, without downloading code. They are separate from library commands under plural `skills`. Update the application/CLI first to obtain a newer bundled skill. Default destination is `~/.agents/skills/racomi`; `--agent codex|claude|cursor` or `--dir PARENT` selects another destination. `--yes` skips the interactive confirmation when installation is already authorized. `skill update --force` discards edits to managed files, so use it only when that loss is intended; unknown files and directories remain protected.
