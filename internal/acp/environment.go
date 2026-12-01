package acp

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// ExecutableDirs includes absolute PATH entries and common user installation
// directories that may be missing from a GUI-launched application's PATH.
func ExecutableDirs() []string {
	dirs := filepath.SplitList(os.Getenv("PATH"))
	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs,
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".opencode", "bin"),
				filepath.Join(home, ".npm-global", "bin"),
				filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".cargo", "bin"),
				filepath.Join(home, ".volta", "bin"),
				filepath.Join(home, ".local", "share", "mise", "shims"),
				filepath.Join(home, ".asdf", "shims"),
			)
			nvmRoot := os.Getenv("NVM_DIR")
			if !filepath.IsAbs(nvmRoot) {
				nvmRoot = filepath.Join(home, ".nvm")
			}
			dirs = append(dirs, VersionedBinDirs(filepath.Join(nvmRoot, "versions", "node"), "bin")...)
		}
	}
	if runtime.GOOS == "darwin" {
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin")
	} else if runtime.GOOS == "linux" {
		dirs = append(dirs, "/usr/local/bin", "/usr/bin", "/bin")
	}
	return absoluteUniqueDirs(dirs)
}

// VersionedBinDirs checks one level of numeric version directories, newest
// first. Callers supply the known installation root and layout.
func VersionedBinDirs(root, binPath string) []string {
	if !filepath.IsAbs(root) {
		return nil
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	type versionDir struct {
		name    string
		version [3]int
	}
	var dirs []versionDir
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		parts := strings.Split(strings.TrimPrefix(entry.Name(), "v"), ".")
		if len(parts) != 3 {
			continue
		}
		major, majorErr := strconv.Atoi(parts[0])
		minor, minorErr := strconv.Atoi(parts[1])
		patch, patchErr := strconv.Atoi(parts[2])
		if majorErr != nil || minorErr != nil || patchErr != nil || min(major, minor, patch) < 0 {
			continue
		}
		dirs = append(dirs, versionDir{name: entry.Name(), version: [3]int{major, minor, patch}})
	}
	slices.SortStableFunc(dirs, func(a, b versionDir) int {
		return slices.CompareFunc(b.version[:], a.version[:], cmp.Compare[int])
	})
	paths := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		paths = append(paths, filepath.Join(root, dir.name, binPath))
	}
	return paths
}

func agentEnvironment(cmd *exec.Cmd) []string {
	var env []string
	for _, entry := range cmd.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		if name == "PATH" || name == "PWD" || name == "OLDPWD" || strings.HasPrefix(name, "STREAMANALYZER_") {
			continue
		}
		env = append(env, entry)
	}
	dirs := append([]string{filepath.Dir(cmd.Path)}, ExecutableDirs()...)
	return append(env, "PATH="+strings.Join(absoluteUniqueDirs(dirs), string(os.PathListSeparator)))
}

func absoluteUniqueDirs(dirs []string) []string {
	unique := make([]string, 0, len(dirs))
	seen := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		dir = filepath.Clean(dir)
		key := dir
		if runtime.GOOS == "windows" {
			key = strings.ToLower(dir)
		}
		if !seen[key] {
			unique = append(unique, dir)
			seen[key] = true
		}
	}
	return unique
}
