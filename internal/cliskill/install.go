// Package cliskill installs the skill bundled with the CLI, independently of
// the desktop application and without fetching or executing remote content.
package cliskill

import (
	"bufio"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"racomi/internal/buildinfo"
)

//go:embed racomi
var bundled embed.FS

const manifestName = ".racomi-skill.json"
const owner = "racomi-cli/skill"

type manifest struct {
	Owner   string            `json:"owner"`
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

type Status struct {
	Path           string `json:"path"`
	Installed      bool   `json:"installed"`
	Managed        bool   `json:"managed"`
	Modified       bool   `json:"modified"`
	Version        string `json:"version,omitempty"`
	BundledVersion string `json:"bundledVersion"`
	UpToDate       bool   `json:"upToDate"`
}

const help = `Usage: skill <install|update|status> [options]

Install or update the racomi skill bundled with this CLI (no network access).
  --agent shared|codex|claude|cursor   Destination agent (default shared)
  --dir PARENT                      Custom skills parent directory
  --yes                             Confirm installation/update without prompting
  --force                           Update modified managed files; unknown files remain protected

Shared: ~/.agents/skills/racomi; Codex: $CODEX_HOME/skills/racomi or ~/.codex/skills/racomi.
Claude: ~/.claude/skills/racomi; Cursor: ~/.cursor/skills/racomi.
Update the CLI to obtain the latest bundled skill. status does not write files.
`

// Run receives arguments after the singular "skill" command.
func Run(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		_, err := io.WriteString(out, help)
		return err
	}
	action := args[0]
	if action != "install" && action != "update" && action != "status" {
		return fmt.Errorf("unknown skill command %q; use skill --help", action)
	}
	flags := flag.NewFlagSet("skill "+action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	agent := flags.String("agent", "shared", "destination agent")
	dir := flags.String("dir", "", "skills parent directory")
	yes := flags.Bool("yes", false, "confirm")
	force := flags.Bool("force", false, "overwrite modified managed files")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		_, err = io.WriteString(out, help)
		return err
	} else if err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments; use skill --help")
	}
	if *force && action != "update" {
		return errors.New("--force is only supported by skill update")
	}
	agentSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "agent" {
			agentSet = true
		}
	})
	if *dir != "" && agentSet {
		return errors.New("choose either --dir or --agent")
	}
	target, err := destination(*agent, *dir)
	if err != nil {
		return err
	}
	files, next, err := bundle()
	if err != nil {
		return err
	}
	if action != "status" {
		if !*yes {
			if _, err = fmt.Fprintf(out, "%s racomi skill %s at %s? [y/N] ", action, next.Version, target); err != nil {
				return err
			}
			line, readErr := bufio.NewReader(in).ReadString('\n')
			if readErr != nil && readErr != io.EOF {
				return readErr
			}
			if strings.ToLower(strings.TrimSpace(line)) != "y" && strings.ToLower(strings.TrimSpace(line)) != "yes" {
				return errors.New("skill installation cancelled; use --yes for an authorized noninteractive install/update")
			}
		}
		if err = writeBundle(target, action, *force, files, next); err != nil {
			return err
		}
	}
	status, _, err := inspect(target, next)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(status)
}

func destination(agent, parent string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if parent == "" {
		switch agent {
		case "shared":
			parent = filepath.Join(home, ".agents", "skills")
		case "codex":
			base := os.Getenv("CODEX_HOME")
			if base == "" {
				base = filepath.Join(home, ".codex")
			}
			parent = filepath.Join(base, "skills")
		case "claude", "cursor":
			parent = filepath.Join(home, "."+agent, "skills")
		default:
			return "", fmt.Errorf("unknown agent %q", agent)
		}
	}
	if parent == "~" {
		parent = home
	} else if strings.HasPrefix(parent, "~/") || strings.HasPrefix(parent, "~\\") {
		parent = filepath.Join(home, parent[2:])
	}
	absolute, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(absolute, "racomi"), nil
}

func digest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func bundle() (map[string][]byte, manifest, error) {
	files := map[string][]byte{}
	next := manifest{Owner: owner, Version: buildinfo.Current().Version, Files: map[string]string{}}
	err := fs.WalkDir(bundled, "racomi", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := bundled.ReadFile(path)
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, "racomi/")
		files[name], next.Files[name] = data, digest(data)
		return nil
	})
	return files, next, err
}

func inspect(target string, next manifest) (Status, manifest, error) {
	status := Status{Path: target, BundledVersion: next.Version}
	previous := manifest{}
	info, err := os.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		return status, previous, nil
	}
	if err != nil {
		return status, previous, err
	}
	status.Installed = true
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return status, previous, fmt.Errorf("skill destination must be a regular directory: %s", target)
	}
	root, err := os.OpenRoot(target)
	if err != nil {
		return status, previous, err
	}
	defer root.Close()
	data, err := readRegular(root, manifestName)
	if errors.Is(err, os.ErrNotExist) {
		return status, previous, nil
	}
	if err != nil {
		return status, previous, err
	}
	if err = json.Unmarshal(data, &previous); err != nil || previous.Owner != owner || len(previous.Files) == 0 {
		return status, manifest{}, errors.New("existing skill has invalid ownership metadata; refusing to replace it")
	}
	for name, hash := range previous.Files {
		if !fs.ValidPath(name) || name == manifestName || strings.Contains(name, "\\") || strings.Contains(name, ":") || len(hash) != sha256.Size*2 {
			return status, manifest{}, errors.New("existing skill has invalid file metadata")
		}
		if _, err = hex.DecodeString(hash); err != nil {
			return status, manifest{}, errors.New("existing skill has invalid file digest")
		}
	}
	status.Managed, status.Version = true, previous.Version
	seen := map[string]bool{}
	err = filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == target {
			return nil
		}
		name, err := filepath.Rel(target, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("skill contains a symlink; refusing to replace %s", path)
		}
		if entry.IsDir() {
			for file := range previous.Files {
				if strings.HasPrefix(file, name+"/") {
					return nil
				}
			}
			return fmt.Errorf("skill contains an unmanaged directory: %s", path)
		}
		if name == manifestName {
			return nil
		}
		expected, known := previous.Files[name]
		if !known {
			return fmt.Errorf("skill contains an unmanaged file: %s", path)
		}
		content, err := readRegular(root, filepath.FromSlash(name))
		if err != nil {
			return err
		}
		seen[name] = true
		if digest(content) != expected {
			status.Modified = true
		}
		return nil
	})
	if err != nil {
		return status, previous, err
	}
	for name := range previous.Files {
		if !seen[name] {
			status.Modified = true
		}
	}
	status.UpToDate = !status.Modified && previous.Version == next.Version && len(previous.Files) == len(next.Files)
	for name, hash := range next.Files {
		if previous.Files[name] != hash {
			status.UpToDate = false
		}
	}
	return status, previous, nil
}

func readRegular(root *os.Root, path string) ([]byte, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return nil, fmt.Errorf("skill file must be a regular file smaller than 4 MiB: %s", path)
	}
	file, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return nil, fmt.Errorf("skill file changed during inspection: %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(data) > 4<<20 {
		return nil, fmt.Errorf("skill file exceeds 4 MiB: %s", path)
	}
	return data, nil
}

func writeBundle(target, action string, force bool, files map[string][]byte, next manifest) error {
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	lock := filepath.Join(parent, ".racomi-skill-install.lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return fmt.Errorf("cannot acquire skill installation lock %s: %w", lock, err)
	}
	defer os.Remove(lock)
	status, previous, err := inspect(target, next)
	if err != nil {
		return err
	}
	if action == "install" && status.Installed {
		return errors.New("skill destination already exists; use skill update for a managed installation")
	}
	if action == "update" && !status.Installed {
		return errors.New("skill is not installed; use skill install first")
	}
	if status.Installed && !status.Managed {
		return errors.New("existing skill is not managed by racomi; choose another --dir or preserve it manually first")
	}
	if status.Modified && !force {
		return errors.New("managed skill files were edited; preserve your edits or explicitly use skill update --force")
	}
	if action == "update" && status.UpToDate {
		return nil
	}
	stage, err := os.MkdirTemp(parent, ".racomi-skill-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for name, data := range files {
		path := filepath.Join(stage, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err = os.WriteFile(path, data, 0644); err != nil {
			return err
		}
	}
	metadata, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, manifestName), metadata, 0644); err != nil {
		return err
	}
	if err = os.Chmod(stage, 0755); err != nil {
		return err
	}
	if !status.Installed {
		return os.Rename(stage, target)
	}
	backup, err := os.MkdirTemp(parent, ".racomi-skill-old-")
	if err != nil {
		return err
	}
	if err = os.Remove(backup); err != nil {
		return err
	}
	if err = os.Rename(target, backup); err != nil {
		return err
	}
	if err = os.Rename(stage, target); err != nil {
		if restoreErr := os.Rename(backup, target); restoreErr != nil {
			return fmt.Errorf("skill update failed: %v; previous skill retained at %s (restore failed: %v)", err, backup, restoreErr)
		}
		return err
	}
	// Remove only the files we inspected, never recursively delete the old tree.
	// Unexpected concurrent additions stay in the backup instead of being lost.
	if err = removeKnown(backup, previous); err != nil {
		return fmt.Errorf("skill updated; previous files remain at %s: %w", backup, err)
	}
	return nil
}

func removeKnown(root string, previous manifest) error {
	directory, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer directory.Close()
	dirs := map[string]bool{}
	for name := range previous.Files {
		path := filepath.FromSlash(name)
		if err := directory.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			dirs[dir] = true
		}
	}
	paths := make([]string, 0, len(dirs))
	for dir := range dirs {
		paths = append(paths, dir)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, dir := range paths {
		if err := directory.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := directory.Remove(manifestName); err != nil {
		return err
	}
	// Windows keeps a directory in use while os.Root holds its handle. Close
	// it before removing the now-empty backup itself; the defer covers errors.
	if err := directory.Close(); err != nil {
		return err
	}
	return os.Remove(root)
}
