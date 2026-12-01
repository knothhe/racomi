//go:build !windows

package cliinstall

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type shellStartup struct {
	path string
	fish bool
}

func (i Installer) zshDirectory() string {
	dir := os.Getenv("ZDOTDIR")
	if !filepath.IsAbs(dir) {
		dir = i.home
	}
	return dir
}

func (i Installer) fishStartup() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(i.home, ".config")
	}
	return filepath.Join(dir, "fish", "config.fish")
}

func (i Installer) shellStartups() ([]shellStartup, error) {
	shell := filepath.Base(os.Getenv("SHELL"))
	if shell == "." {
		shell = "bash"
		if runtime.GOOS == "darwin" {
			shell = "zsh"
		}
	}
	switch shell {
	case "zsh":
		dir := i.zshDirectory()
		return []shellStartup{{path: filepath.Join(dir, ".zprofile")}, {path: filepath.Join(dir, ".zshrc")}}, nil
	case "bash":
		// Bash reads the first existing login profile. If none exists, create
		// .profile so a later user-created Bash profile can source it.
		login := filepath.Join(i.home, ".profile")
		for _, name := range []string{".bash_profile", ".bash_login"} {
			path := filepath.Join(i.home, name)
			if _, err := os.Lstat(path); err == nil {
				login = path
				break
			} else if !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
		return []shellStartup{{path: login}, {path: filepath.Join(i.home, ".bashrc")}}, nil
	case "fish":
		// Fish reads conf.d before config.fish. Install after user PATH setup.
		return []shellStartup{{path: i.fishStartup(), fish: true}}, nil
	default:
		return nil, fmt.Errorf("Automatic PATH setup is unavailable for shell %s", shell)
	}
}

func (i Installer) pathConfigured() bool {
	files, err := i.shellStartups()
	if err != nil {
		return false
	}
	for _, file := range files {
		_, data, _, err := readShellStartup(file.path)
		if err != nil {
			return false
		}
		body := string(data)
		start, end, separator, err := i.pathBlockBounds(body)
		if err != nil || start == end || body[start:end] != i.pathBlock(file.fish, separator) {
			return false
		}
	}
	return true
}

type startupEdit struct {
	path string
	old  []byte
	next string
	mode os.FileMode
}

func (i Installer) configurePath(add bool) error {
	files, shellErr := i.shellStartups()
	selected := map[string]bool{}
	for _, file := range files {
		selected[file.path] = true
	}
	if add {
		dir := filepath.Dir(i.Path)
		if !filepath.IsAbs(dir) || strings.ContainsAny(dir, ":\r\n\x00") {
			return errors.New("CLI installation directory cannot be added to PATH")
		}
		if shellErr != nil {
			return shellErr
		}
	} else {
		// Remove blocks for this command even if the login shell changed.
		dir := i.zshDirectory()
		files = append(files, shellStartup{path: filepath.Join(dir, ".zprofile")}, shellStartup{path: filepath.Join(dir, ".zshrc")}, shellStartup{path: i.fishStartup(), fish: true})
		for _, name := range []string{".bash_profile", ".bash_login", ".profile", ".bashrc"} {
			files = append(files, shellStartup{path: filepath.Join(i.home, name)})
		}
	}

	var edits []startupEdit
	seen := map[string]bool{}
	for _, file := range files {
		path, data, mode, err := readShellStartup(file.path)
		if err != nil {
			if !add && !selected[file.path] {
				continue
			}
			return fmt.Errorf("Cannot configure PATH in %s: %w", file.path, err)
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		body := string(data)
		start, end, separator, err := i.pathBlockBounds(body)
		if err != nil {
			return fmt.Errorf("Cannot configure PATH in %s: %w", file.path, err)
		}
		next := body
		if add {
			if start != end {
				next = body[:start] + i.pathBlock(file.fish, separator) + body[end:]
			} else {
				next += i.pathBlock(file.fish, next != "" && !strings.HasSuffix(next, "\n"))
			}
		} else if start != end {
			// Keep the separator if the user or another channel appended
			// content after this block. It now separates their lines.
			if separator && end < len(body) {
				start++
			}
			next = body[:start] + body[end:]
		}
		if body != next {
			edits = append(edits, startupEdit{path: path, old: data, next: next, mode: mode})
		}
	}

	for index, edit := range edits {
		if err := edit.write(); err != nil {
			// Bash can use two files. Restore any already written if a later
			// one failed so the user can retry the same installation.
			err = fmt.Errorf("Cannot configure PATH in %s: %w", edit.path, err)
			for j := index - 1; j >= 0; j-- {
				if restoreErr := edits[j].restore(); restoreErr != nil {
					err = errors.Join(err, fmt.Errorf("Cannot restore %s: %w", edits[j].path, restoreErr))
				}
			}
			return err
		}
	}
	return nil
}

func (e startupEdit) write() error {
	if err := os.MkdirAll(filepath.Dir(e.path), 0700); err != nil {
		return err
	}
	return atomicWrite(e.path, []byte(e.next), e.mode)
}

func (e startupEdit) restore() error {
	if e.old == nil {
		return os.Remove(e.path)
	}
	return atomicWrite(e.path, e.old, e.mode)
}

func readShellStartup(path string) (string, []byte, os.FileMode, error) {
	target, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		// Do not replace dangling symlinks with a different startup file.
		if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
			return path, nil, 0600, nil
		}
	}
	if err != nil {
		return "", nil, 0, err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return "", nil, 0, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", nil, 0, errors.New("shell startup file must be a regular file smaller than 1 MiB")
	}
	data, err := os.ReadFile(target)
	if err == nil && strings.IndexByte(string(data), 0) != -1 {
		err = errors.New("shell startup file is not text")
	}
	return target, data, info.Mode().Perm(), err
}

func (i Installer) pathMarkers() (string, string) {
	// Marker names stay stable when the data directory moves. Distinct
	// command names let Dev and stable use the same dotfiles.
	name := filepath.Base(i.Path)
	return "# >>> racomi CLI PATH (" + name + ") >>>", "# <<< racomi CLI PATH (" + name + ") <<<"
}

const separatorMarker = " (added line break)"

func (i Installer) pathBlockBounds(body string) (int, int, bool, error) {
	opening, closing := i.pathMarkers()
	start, end, offset := -1, -1, 0
	separator := false
	for _, line := range strings.SplitAfter(body, "\n") {
		label := strings.TrimRight(line, "\r\n")
		switch label {
		case opening, opening + separatorMarker:
			if start != -1 {
				return 0, 0, false, errors.New("duplicate racomi PATH marker")
			}
			start = offset
			separator = label != opening && start > 0
			if separator {
				start--
			}
		case closing:
			if start == -1 || end != -1 {
				return 0, 0, false, errors.New("unmatched racomi PATH marker")
			}
			end = offset + len(line)
		}
		offset += len(line)
	}
	if start == -1 {
		return 0, 0, false, nil
	}
	if end == -1 {
		return 0, 0, false, errors.New("unmatched racomi PATH marker")
	}
	return start, end, separator, nil
}

func (i Installer) pathBlock(fish, separator bool) string {
	opening, closing := i.pathMarkers()
	if separator {
		opening = "\n" + opening + separatorMarker
	}
	dir := filepath.Dir(i.Path)
	if fish {
		// Within fish single quotes, only backslash and apostrophe escape.
		dir = strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(dir)
		return opening + "\nfish_add_path --path --move --prepend -- '" + dir + "'\n" + closing + "\n"
	}
	dir = "'" + strings.ReplaceAll(dir, "'", "'\\''") + "'"
	// Remove earlier copies of this entry so repeated shell starts, and
	// configurations that source another profile, cannot grow PATH.
	return opening + `
_racomi_cli_prepend_path() {
    local rest="${PATH-}" entry result="$1"
    if [ -n "$rest" ]; then
        while :; do
            entry=${rest%%:*}
            if [ "$entry" != "$1" ]; then
                result="$result:$entry"
            fi
            [ "$rest" != "$entry" ] || break
            rest=${rest#*:}
        done
    fi
    export PATH="$result"
}
_racomi_cli_prepend_path ` + dir + `
unset -f _racomi_cli_prepend_path
` + closing + "\n"
}
