// Package cli defines the public command vocabulary for the desktop service.
// It deliberately does not open the skill store: every data operation uses the
// running app's locks, preview sessions and existing validation.
package cli

type Parameter struct {
	Name    string
	Kind    string
	Default string // JSON default; empty means required.
}

type Command struct {
	Name        string
	Method      string
	Description string
	Parameters  []Parameter
	Input       string // Parameter populated by --input FILE (or stdin with -).
	Select      string // Dot-separated projection from GetState.
	Lookup      string // Locally consumed ID/key parameter for a projected list.
	Confirm     bool
}

func str(name string) Parameter       { return Parameter{Name: name, Kind: "string"} }
func path(name string) Parameter      { return Parameter{Name: name, Kind: "path"} }
func optional(name string) Parameter  { return Parameter{Name: name, Kind: "string", Default: `""`} }
func object(name string) Parameter    { return Parameter{Name: name, Kind: "object"} }
func array(name string) Parameter     { return Parameter{Name: name, Kind: "array"} }
func selection(name string) Parameter { return Parameter{Name: name, Kind: "array", Default: `[]`} }
func boolean(name string) Parameter   { return Parameter{Name: name, Kind: "bool"} }

// Commands is also the server's explicit RPC allowlist. UI lifecycle callbacks,
// file pickers and generic raw target mutation are intentionally not exposed.
var Commands = []Command{
	{Name: "status", Method: "GetState", Description: "Read the library, targets, snapshots and redacted cloud status"},
	{Name: "discover search", Method: "Search", Description: "Search skills.sh", Parameters: []Parameter{str("query")}},
	{Name: "discover list", Method: "ListSkills", Description: "Browse skills.sh (page starts at 0)", Parameters: []Parameter{{Name: "page", Kind: "int", Default: `0`}}},
	{Name: "discover preview", Method: "Preview", Description: "Preview a Git or skills.sh source without installing", Parameters: []Parameter{str("source"), optional("ref"), optional("subpath")}},
	{Name: "discover preview-hub", Method: "PreviewHubRepository", Description: "Preview all available skills from a hub repository", Parameters: []Parameter{str("source"), optional("ref"), optional("subpath")}},
	{Name: "discover preview-local", Method: "PreviewLocal", Description: "Preview a local skill directory", Parameters: []Parameter{path("path")}},
	{Name: "discover availability", Method: "CheckHubAvailability", Description: "Check availability of skills.sh URLs", Parameters: []Parameter{array("urls")}},

	{Name: "skills list", Method: "GetState", Description: "List installed skills", Select: "state.skills"},
	{Name: "skills show", Method: "GetState", Description: "Show an installed skill by ID", Select: "state.skills", Lookup: "id", Parameters: []Parameter{str("id")}},
	{Name: "skills document", Method: "ReadSkillDocument", Description: "Read an installed SKILL.md; use --raw for Markdown", Parameters: []Parameter{str("id")}},
	{Name: "skills install", Method: "Install", Description: "Install chosen paths from an existing preview", Parameters: []Parameter{str("preview-id"), array("paths")}},
	{Name: "skills check-updates", Method: "CheckUpdates", Description: "Check upstream skill versions without updating"},
	{Name: "skills update", Method: "UpdateSkills", Description: "Update installed skills by ID; deployment remains manual", Parameters: []Parameter{array("ids")}},
	{Name: "skills remove", Method: "RemoveSkills", Description: "Remove installed skills by ID; existing deployments remain until apply", Parameters: []Parameter{array("ids")}, Confirm: true},
	{Name: "skills relink", Method: "RelinkSourceSkill", Description: "Relink a local skill to a source catalog entry", Parameters: []Parameter{str("skill-id"), str("source-id"), str("subpath")}},

	{Name: "sources list", Method: "GetState", Description: "List registered sources and their catalogs", Select: "state.sources"},
	{Name: "sources show", Method: "GetState", Description: "Show a source and its refreshed catalog", Select: "state.sources", Lookup: "id", Parameters: []Parameter{str("id")}},
	{Name: "sources save", Method: "SaveSource", Description: "Create or edit a source record (mode: selected or all)", Parameters: []Parameter{object("source")}, Input: "source"},
	{Name: "sources save-checked", Method: "SaveSourceChecked", Description: "Save a source only if its previous record still matches", Parameters: []Parameter{object("source"), {Name: "expected", Kind: "nullable-object"}}, Input: "source"},
	{Name: "sources delete", Method: "DeleteSource", Description: "Remove a source registration; retain installed skills", Parameters: []Parameter{str("id")}, Confirm: true},
	{Name: "sources refresh", Method: "RefreshSource", Description: "Refresh catalog and upstream status without replacing local skills", Parameters: []Parameter{str("id")}},
	{Name: "sources sync", Method: "SyncSource", Description: "Sync reviewed catalog paths at the exact refreshed revision", Parameters: []Parameter{str("id"), str("revision"), selection("paths")}},

	{Name: "presets list", Method: "GetState", Description: "List named skill presets", Select: "state.presets"},
	{Name: "presets show", Method: "GetState", Description: "Show a preset by ID", Select: "state.presets", Lookup: "id", Parameters: []Parameter{str("id")}},
	{Name: "presets save", Method: "SavePreset", Description: "Create or edit a preset record", Parameters: []Parameter{object("preset")}, Input: "preset"},
	{Name: "presets save-checked", Method: "SavePresetChecked", Description: "Save a preset only if its previous record still matches", Parameters: []Parameter{object("preset"), {Name: "expected", Kind: "nullable-object"}}, Input: "preset"},
	{Name: "presets delete", Method: "DeletePreset", Description: "Delete a preset; retain its skills", Parameters: []Parameter{str("id")}, Confirm: true},

	{Name: "projects list", Method: "GetState", Description: "List configured projects", Select: "projects"},
	{Name: "projects show", Method: "GetState", Description: "Show a project by ID", Select: "projects", Lookup: "id", Parameters: []Parameter{str("id")}},
	{Name: "projects save", Method: "SaveProject", Description: "Create or edit a project record without deploying", Parameters: []Parameter{object("project")}, Input: "project"},
	{Name: "projects delete", Method: "DeleteProject", Description: "Delete a project registration (clean deployed skills first)", Parameters: []Parameter{str("id")}, Confirm: true},
	{Name: "projects reorder", Method: "ReorderProjects", Description: "Set project order using the complete ordered ID list", Parameters: []Parameter{array("ids")}},
	{Name: "projects select", Method: "SetProjectSelectionWithSources", Description: "Replace direct skill, preset and source selections without deploying", Parameters: []Parameter{str("id"), selection("skills"), selection("presets"), selection("sources")}},
	{Name: "projects plan", Method: "PlanProject", Description: "Preview additions, removals, conflicts and fingerprints", Parameters: []Parameter{str("id")}},
	{Name: "projects apply", Method: "ApplyProject", Description: "Apply saved selections with conflict protection", Parameters: []Parameter{str("id")}},
	{Name: "projects force-apply", Method: "ForceApplyProject", Description: "Apply an unchanged reviewed plan, overwriting listed conflicts", Parameters: []Parameter{str("id"), object("reviewed")}, Input: "reviewed", Confirm: true},
	{Name: "projects plan-many", Method: "PlanProjects", Description: "Preview a batch of projects", Parameters: []Parameter{array("ids")}},
	{Name: "projects apply-many", Method: "ApplyProjects", Description: "Apply a batch of projects atomically", Parameters: []Parameter{array("ids")}},
	{Name: "projects force-apply-many", Method: "ForceApplyProjects", Description: "Apply a reviewed batch plan; local conflicts may be overwritten", Parameters: []Parameter{array("ids"), object("reviewed")}, Input: "reviewed", Confirm: true},

	{Name: "global list", Method: "GetState", Description: "List built-in and custom global directories and their keys", Select: "globalApplications"},
	{Name: "global show", Method: "GetState", Description: "Show a global application by key", Select: "globalApplications", Lookup: "key", Parameters: []Parameter{str("key")}},
	{Name: "global select", Method: "SetGlobalSelectionWithSources", Description: "Replace one global directory's selections without deploying", Parameters: []Parameter{str("key"), selection("skills"), selection("presets"), selection("sources")}},
	{Name: "global select-many", Method: "SetGlobalSelectionsWithSources", Description: "Replace selections for several global directories", Parameters: []Parameter{array("keys"), selection("skills"), selection("presets"), selection("sources")}},
	{Name: "global plan", Method: "PlanGlobal", Description: "Preview a global deployment", Parameters: []Parameter{str("key")}},
	{Name: "global apply", Method: "ApplyGlobal", Description: "Apply a global deployment with conflict protection", Parameters: []Parameter{str("key")}},
	{Name: "global force-apply", Method: "ForceApplyGlobal", Description: "Apply an unchanged reviewed global plan with overwrite permission", Parameters: []Parameter{str("key"), object("reviewed")}, Input: "reviewed", Confirm: true},
	{Name: "global plan-many", Method: "PlanGlobals", Description: "Preview a batch of global directories", Parameters: []Parameter{array("keys")}},
	{Name: "global apply-many", Method: "ApplyGlobals", Description: "Apply a batch of global directories atomically", Parameters: []Parameter{array("keys")}},
	{Name: "global force-apply-many", Method: "ForceApplyGlobals", Description: "Apply a reviewed global batch plan with overwrite permission", Parameters: []Parameter{array("keys"), object("reviewed")}, Input: "reviewed", Confirm: true},
	{Name: "global save-directory", Method: "SaveGlobalDirectory", Description: "Create or edit a custom global directory record", Parameters: []Parameter{object("directory")}, Input: "directory"},
	{Name: "global delete-directory", Method: "DeleteGlobalDirectory", Description: "Delete a custom global directory after cleaning deployments", Parameters: []Parameter{str("id")}, Confirm: true},

	{Name: "snapshots list", Method: "GetState", Description: "List local recovery snapshots", Select: "snapshots"},
	{Name: "snapshots create", Method: "CreateSnapshot", Description: "Create a local recovery snapshot"},
	{Name: "snapshots restore", Method: "RestoreSnapshot", Description: "Restore local library; reset target selections without deploying", Parameters: []Parameter{str("id")}, Confirm: true},
	{Name: "backup export", Method: "ExportBackup", Description: "Export the library to a ZIP file", Parameters: []Parameter{path("file")}},
	{Name: "backup import", Method: "ImportBackup", Description: "Restore library from ZIP; reset local selections without deploying", Parameters: []Parameter{path("file")}, Confirm: true},
	{Name: "migration default-path", Method: "DefaultSkillsManagerPath", Description: "Show the default skills-manager database path"},
	{Name: "migration preview", Method: "PreviewSkillsManager", Description: "Preview a skills-manager database import", Parameters: []Parameter{path("file")}},
	{Name: "migration import", Method: "ImportSkillsManager", Description: "Import the previously reviewed skills-manager preview", Parameters: []Parameter{str("preview-id")}, Confirm: true},

	{Name: "cloud status", Method: "GetCloudSyncStatus", Description: "Read redacted configuration and unresolved conflicts"},
	{Name: "cloud configure", Method: "SaveCloudSyncConfig", Description: "Save S3 or R2 sync configuration; pass credentials via --input", Parameters: []Parameter{object("config")}, Input: "config"},
	{Name: "cloud test", Method: "TestCloudSyncConnection", Description: "Test object permissions and conditional writes for a configuration", Parameters: []Parameter{object("config")}, Input: "config"},
	{Name: "cloud sync", Method: "SyncCloud", Description: "Run an encrypted two-way cloud synchronization"},
	{Name: "cloud resolve", Method: "ResolveCloudSync", Description: "Commit explicit local/remote choices for current conflicts", Parameters: []Parameter{object("resolutions")}, Input: "resolutions"},
	{Name: "cloud backups", Method: "ListCloudBackups", Description: "List cloud recovery history"},
	{Name: "cloud restore", Method: "RestoreCloudBackup", Description: "Restore a cloud version and publish it as a new sync version", Parameters: []Parameter{str("id")}, Confirm: true},
	{Name: "r2 status", Method: "GetR2OAuthStatus", Description: "Read Cloudflare connection status"},
	{Name: "r2 login", Method: "StartR2OAuth", Description: "Open Cloudflare authorization in the browser"},
	{Name: "r2 cancel", Method: "CancelR2OAuth", Description: "Cancel a pending Cloudflare authorization"},
	{Name: "r2 accounts", Method: "ListR2Accounts", Description: "List available Cloudflare accounts"},
	{Name: "r2 buckets", Method: "ListR2Buckets", Description: "List private buckets in an account", Parameters: []Parameter{str("account-id"), optional("jurisdiction")}},
	{Name: "r2 configure-bucket", Method: "ConfigureR2Bucket", Description: "Prepare an R2 sync profile for an existing bucket", Parameters: []Parameter{str("account-id"), str("bucket"), optional("jurisdiction")}},
	{Name: "r2 discard", Method: "DiscardR2Connection", Description: "Discard an unused candidate R2 connection", Parameters: []Parameter{str("connection-id")}, Confirm: true},
	{Name: "r2 logout", Method: "DisconnectR2OAuth", Description: "Disconnect Cloudflare and revoke racomi R2 tokens", Confirm: true},

	{Name: "settings get", Method: "GetState", Description: "Read portable application settings", Select: "state.settings"},
	{Name: "settings set", Method: "SaveSettingsPatch", Description: "Patch named settings, preserving other values", Parameters: []Parameter{object("patch"), {Name: "only-missing", Kind: "bool", Default: `false`}}, Input: "patch"},
	{Name: "settings directories", Method: "GetState", Description: "List built-in directory IDs and paths", Select: "directoryOptions"},
	{Name: "settings fonts", Method: "ListInterfaceFonts", Description: "List installed interface fonts"},
	{Name: "settings omarchy", Method: "GetOmarchyTheme", Description: "Read the detected Omarchy palette"},
	{Name: "app info", Method: "GetBuildInfo", Description: "Read the running desktop application's build identity"},
	{Name: "app preferences", Method: "GetState", Description: "Read local desktop preferences", Select: "desktopPreferences"},
	{Name: "app lightweight", Method: "SetLightweight", Description: "Enable or disable tray mode", Parameters: []Parameter{boolean("enabled")}},
	{Name: "app open-at-login", Method: "SetOpenAtLogin", Description: "Enable or disable launch at login", Parameters: []Parameter{boolean("enabled")}},
	{Name: "app updates", Method: "GetUpdaterState", Description: "Read application update availability and preferences"},
	{Name: "app check-updates", Method: "CheckApplicationUpdates", Description: "Check for an app update (desktop UI handles installation)"},
	{Name: "app automatic-updates", Method: "SetAutomaticUpdates", Description: "Enable or disable automatic application update checks", Parameters: []Parameter{boolean("enabled")}},
	{Name: "app cli-status", Method: "GetCLIStatus", Description: "Inspect the optional installed CLI and PATH status"},
}
