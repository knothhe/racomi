# racomi CLI

CLI 复用正在运行的桌面应用，覆盖发现、来源、技能、预设、项目／全局部署、备份、迁移、S3／R2 云同步和设置。CLI 不独立打开数据文件，因此桌面与终端共享锁、预览会话、冲突检查和部署记录。

## 安装与连接

在桌面应用的“设置 → 命令行工具”查看安装路径，明确点击安装。启动、升级应用不会自动安装或更新终端命令；更新后可在同一位置点击更新 CLI，或卸载。安装不会修改 shell 配置或 PATH。按设置中的提示将安装目录放在 PATH 的最前面，或直接调用显示的绝对路径。CLI 与旧桌面启动器同名；若旧启动器在 PATH 中更靠前，会打开桌面而不是执行 CLI，设置会提示这一情况。

- 正式版：`racomi`，Windows 为 `racomi.exe`。
- Dev 版：`racomi-dev`，Windows 为 `racomi-dev.exe`。
- 原有 `racomi`／`racomi-dev` 桌面启动器保留在原位置，CLI 使用独立目录，不覆盖它们。

Unix 的 CLI 默认安装到 `~/.local/share/racomi/bin/racomi`，Dev 版为 `~/.local/share/racomi-dev/bin/racomi-dev`；设置了绝对路径 `XDG_DATA_HOME` 时以其替代 `~/.local/share`。Windows 使用 `%LOCALAPPDATA%/racomi/bin/racomi.exe` 或 `%LOCALAPPDATA%/racomi-dev/bin/racomi-dev.exe`。例如，使用默认 Unix 安装路径时，可按需把对应命令加入当前 shell：

```sh
export PATH="$HOME/.local/share/racomi/bin:$PATH"
# Dev 版
export PATH="$HOME/.local/share/racomi-dev/bin:$PATH"
```

以下示例使用正式版命令；Dev 版替换命令名。执行数据命令时保持对应桌面应用运行；关闭窗口后的轻量模式也可连接。CLI 不会自行启动应用。默认使用相同发行渠道的数据目录，指定其他桌面数据配置可用 `--data-dir /absolute/path` 或 `RACOMI_DATA_DIR`。

```sh
racomi --help
racomi sources --help
racomi projects force-apply --help
racomi --version
racomi status
```

帮助、CLI 版本和 `skill` 子命令无需连接应用。`app info` 返回正在运行的桌面应用版本。

## 命令划分

| 子命令组 | 能力 |
| --- | --- |
| `discover` | skills.sh 搜索、分页列表、Git／skills.sh／本地预览、hub 可用性检查 |
| `sources` | 来源列表、详情、新建／编辑、刷新清单、按已审阅版本同步、删除 |
| `skills` | 已安装技能列表、详情、SKILL.md、从预览安装、检查更新、批量更新／移除、重新关联来源 |
| `presets` | 预设列表、详情、新建／编辑、检查并发变化后保存、删除 |
| `projects` | 项目配置、排序、选择、预览、普通／强制应用、批量部署、删除 |
| `global` | 全局目录选择、普通／强制／批量部署、自定义全局目录管理 |
| `snapshots` | 本地快照列表、创建、恢复 |
| `backup` | ZIP 导出、恢复 |
| `migration` | skills-manager 默认路径、预览、导入 |
| `cloud` | 配置、连接测试、同步、冲突解决、云历史列表与恢复 |
| `r2` | Cloudflare 登录／取消／退出、账号与桶列表、配置桶、丢弃未使用连接 |
| `settings` | 读取／局部修改设置、内置目录、字体、Omarchy 配色 |
| `app` | 应用版本、桌面偏好、轻量模式、自启、应用更新、CLI 安装状态 |
| `skill` | 安装、更新和查询 CLI 自带的 racomi agent skill |

窗口操作和文件选择对话框由桌面 UI 提供；CLI 直接接收路径。应用更新仍使用桌面的签名更新流程，`app check-updates` 发起检查。复制／软链接、模板、默认目录、语言、外观、字体、导航设置通过 `settings set` 修改。

## 参数与输出

成功结果默认是 JSON，输出到 stdout；错误只输出到 stderr。`--json` 可显式指定默认输出。`skills document ID --raw` 输出原始 Markdown。退出码：`0` 成功，`1` 操作失败，`2` 参数错误或缺少必要确认。请求默认最多等待 10 分钟，可用 `--timeout 2m` 修改；Ctrl+C 取消请求，已完成的操作不会因此撤回。

简单参数可直接写在命令后，也可使用帮助中列出的同名选项；数组参数接受 JSON 字符串。最后一个数组参数也可写成多个 ID／路径，例如 `skills update ID1 ID2`。布尔值使用 `true`／`false`。

结构化命令支持 `--input FILE`，读取该命令指定的 JSON 对象；`--input -` 从标准输入读取。`--args-file FILE`／`--args-file -` 则读取该命令的完整、有序 JSON 参数数组，`--args JSON` 可直接传入。不要将云凭据或加密口令放入命令行参数、shell 历史或普通日志；使用权限受限的文件或标准输入。输入大小限制为 4 MiB。

删除、恢复、强制覆盖、迁移导入和断开 Cloudflare 需要显式 `--yes`。它表示已了解该操作的影响，不会绕过后端验证或部署冲突。`--yes` 不会把普通 apply 变成强制覆盖。

## 从发现到部署

```sh
racomi discover search "frontend"
racomi discover preview owner/repository --ref main --subpath skills
racomi discover preview-local ./my-skills
```

预览返回 `id`、`candidates`、版本与提示。选择实际 `subpath`，不要把技能显示名称当作路径；同名变体只选择一个。预览会话属于当前桌面进程，应用重启后重新预览。

```sh
racomi skills install PREVIEW_ID skills/example skills/another
racomi skills list
racomi skills document SKILL_ID --raw
racomi skills check-updates
racomi skills update SKILL_ID
```

注册来源的 `source.json` 示例：

```json
{
  "name": "Team skills",
  "repository": "https://github.com/owner/repository",
  "ref": "main",
  "subpath": "skills",
  "mode": "selected"
}
```

```sh
racomi sources save --input source.json
racomi sources list
racomi sources refresh SOURCE_ID
racomi sources show SOURCE_ID
racomi sources sync SOURCE_ID REVIEWED_REVISION skills/example
```

`selected` 表示挑选安装；`all` 表示整库订阅。`sources refresh` 仅刷新清单，不替换本地内容。`sources sync` 必须使用刚审阅清单中的完整 `revision`；整库订阅可省略路径，此时按原有订阅规则同步全部有效技能。刷新或版本检查失败时先处理原因，不能用旧版本参数绕过。上游移除仍保留本地版本。

创建 `preset.json`：

```json
{
  "name": "Frontend",
  "description": "UI development tools",
  "skillIds": ["SKILL_ID"]
}
```

```sh
racomi presets save --input preset.json
racomi presets list
```

创建 `project.json`；`path` 必须是本机存在的项目根目录绝对路径：

```json
{
  "name": "My project",
  "path": "/absolute/path/to/project",
  "directoryIds": ["agents", "claude"]
}
```

```sh
racomi projects save --input project.json
racomi projects list
racomi projects select PROJECT_ID --skills '[]' --presets '["PRESET_ID"]' --sources '[]'
racomi projects plan PROJECT_ID
racomi projects apply PROJECT_ID
```

`select` **替换完整选择**：未提供的 `--skills`、`--presets`、`--sources` 均为空数组。要保留某类选择，先用 `show` 读取并显式带回；`projects select PROJECT_ID` 会清空全部选择。直接技能、预设、来源已安装技能取并集。选择、编辑预设和更新本地技能均不直接部署，仍需手动 plan／apply。

全局配置使用 `global list` 返回的 `key`，而不是项目 ID：

```sh
racomi global list
racomi global select codex-user --presets '["PRESET_ID"]'
racomi global plan codex-user
racomi global apply codex-user
racomi projects plan-many PROJECT_ID_1 PROJECT_ID_2
racomi projects apply-many PROJECT_ID_1 PROJECT_ID_2
racomi global select-many --keys '["codex-user","claude-user"]' --presets '["PRESET_ID"]'
racomi global plan-many codex-user claude-user
racomi global apply-many codex-user claude-user
```

普通 apply 保留现有的冲突保护。需要强制覆盖时，保存并审阅原始完整计划，包括 `overwrite`、`blockingConflicts` 和各目录 `fingerprint`：

```sh
racomi projects plan PROJECT_ID > reviewed-plan.json
# 审阅计划中的所有覆盖／删除路径，按需备份这些现有文件。
racomi projects force-apply PROJECT_ID --input reviewed-plan.json --yes
```

强制覆盖不会为这些未托管文件创建恢复副本；本地库快照不能替代它们的备份。计划生成后文件或选择发生变化，强制应用会失败，须重新预览并审阅。批量操作使用 `plan-many` 与 `force-apply-many --ids '["ID1","ID2"]' --input reviewed-plan.json --yes`；全局对应 `--keys`。不能用新生成但未审阅的计划自动重试。

编辑已有来源／预设时，带回从 `show` 获取的完整记录和 `id`。需要检测桌面或云同步的并发修改，可使用 `save-checked --args-file edits.json`，文件是 `[修改后的记录, 原始记录]`；创建时第二项为 `null`。项目编辑同样保留现有完整记录，避免清空选择或目录。

## 设置与目录

```sh
racomi settings get
racomi settings directories
racomi settings fonts
racomi settings set --input settings-patch.json
```

`settings-patch.json` 只包含要修改的设置字段，例如：

```json
{
  "deploymentMode": "symlink",
  "locale": "zh-CN",
  "theme": "dark",
  "defaultProjectDirectories": ["agents", "claude"],
  "customProjectDirectories": [
    {"id": "team-skills", "name": "Team skills", "path": ".team/skills"}
  ]
}
```

数组字段替换整个数组；保留已有模板时须带回完整列表。项目模板新增路径必须相对项目根目录，模板变更不迁移已有项目保存的目录快照。模板选择和具体规则沿用桌面应用。部署模式变更仅标记待应用。

自定义全局目录使用 `global save-directory --input directory.json`，例如 `{"name":"Custom skills","path":"/absolute/path/to/skills"}`。编辑时带回现有 `id`；有部署的目录改路径或删除前，先清空选择并 plan／apply 清理。内置全局目录不能编辑或删除。

```sh
racomi app preferences
racomi app lightweight true
racomi app open-at-login false
racomi app automatic-updates true
racomi app check-updates
racomi app cli-status
```

## 备份、迁移与云同步

```sh
racomi snapshots create
racomi snapshots list
racomi backup export ./racomi-backup.zip
racomi backup import ./racomi-backup.zip --yes
racomi snapshots restore SNAPSHOT_ID --yes
racomi migration default-path --raw
racomi migration preview /absolute/path/skills-manager.db
racomi migration import PREVIEW_ID --yes
```

快照／ZIP 恢复替换本地技能库，保留本机项目和部署记录并清空选择；恢复不会改写部署目录。重新选择后手动应用。迁移使用当前桌面进程内有效的预览 ID。

手动 S3 配置文件示例（以下秘密值仅是占位符）：

```json
{
  "provider": "s3",
  "endpoint": "https://ACCOUNT.r2.cloudflarestorage.com",
  "region": "auto",
  "bucket": "private-racomi",
  "prefix": "racomi",
  "accessKeyId": "REPLACE_WITH_ACCESS_KEY_ID",
  "secretAccessKey": "REPLACE_WITH_SECRET",
  "passphrase": "REPLACE_WITH_ENCRYPTION_PASSPHRASE",
  "pathStyle": true,
  "autoSync": false,
  "intervalMinutes": 5
}
```

```sh
racomi cloud test --input /private/path/cloud-config.json
racomi cloud configure --input /private/path/cloud-config.json
racomi cloud status
racomi cloud sync
racomi cloud resolve --input resolutions.json
racomi cloud backups
racomi cloud restore BACKUP_ID --yes
```

`resolutions.json` 是以当前冲突 `key` 为键、`"local"` 或 `"remote"` 为值的对象，例如 `{"preset:ID":"local"}`；使用 `cloud status` 返回的真实 key，不猜测格式。同步会传播删除，恢复云历史会发布新的同步版本。状态中的配置不回显已保存的秘密值。连接测试会写入并删除测试对象。云自动同步仍只在桌面应用运行期间执行。

R2 OAuth 流程：`r2 login` 打开浏览器授权，用 `r2 status` 查询结果，随后 `r2 accounts`、`r2 buckets ACCOUNT_ID [JURISDICTION]`、`r2 configure-bucket ACCOUNT_ID BUCKET [JURISDICTION]`。配置桶返回候选配置；将该配置与加密口令、自动同步偏好写入私有文件，再 `cloud test`／`cloud configure`。放弃候选连接可 `r2 discard CONNECTION_ID --yes`，退出登录可 `r2 logout --yes`。

## 安装和更新 racomi skill

自带 skill 指导 Agent 使用上述命令，不执行技能中的脚本。默认安装到共享用户目录 `~/.agents/skills/racomi`；也可选 Agent 或自定义父目录。执行安装／更新会显示目标路径并等待确认；已明确授权的自动化可以使用 `--yes`。

```sh
racomi skill install
racomi skill install --agent codex
racomi skill install --dir /absolute/project/.agents/skills
racomi skill status
racomi skill update
```

`--agent` 支持 `shared`、`codex`、`claude`、`cursor`，其中 Codex 遵循 `CODEX_HOME`。`--dir` 指的是包含 `racomi` 子目录的父目录。状态和更新时使用与安装相同的目标参数。更新来自当前 CLI 打包的版本，不从网络下载未固定内容；先更新应用与 CLI，再执行 `skill update`。更新保留来源不明的目录；本地修改过的受管理 skill 需明确 `--force` 后才能覆盖。首次安装不会悄悄替换已有 skill。
