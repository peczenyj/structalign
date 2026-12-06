// Package config handles persistent defaults via environment variables and
// .structalignrc files.
package config

import (
	"bufio"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// EnvName derives the environment variable name for a flag name,
// e.g. "skip-cache-padded" -> "STRUCTALIGN_SKIP_CACHE_PADDED".
func EnvName(flagName string) string {
	name := strings.ReplaceAll(flagName, "-", "_")

	return "STRUCTALIGN_" + strings.ToUpper(name)
}

// Load reads and merges .structalignrc files from the home directory and the
// current working directory. CWD settings override home settings.
// Returns the merged key-value map.
func Load(home, cwd string) map[string]string {
	merged := make(map[string]string)

	// Home directory rc (personal base)
	if home != "" {
		merge(merged, parseRC(filepath.Join(home, ".structalignrc")))
	}

	// CWD directory rc (project overrides)
	if cwd != "" {
		merge(merged, parseRC(filepath.Join(cwd, ".structalignrc")))
	}

	return merged
}

func merge(dst, src map[string]string) {
	maps.Copy(dst, src)
}

// parseRC reads a key = value file, ignoring # comments and blank lines.
func parseRC(path string) map[string]string {
	kv := make(map[string]string)

	//nolint:gosec // G304: by design, path is the .structalignrc of the user's home or working directory
	f, err := os.Open(path)
	if err != nil {
		return kv
	}
	defer f.Close() //nolint:errcheck // read-only file: nothing to do if Close fails

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		// Split at the first '='
		k, v, found := strings.Cut(line, "=")
		if !found {
			continue
		}

		k = strings.TrimSpace(k)

		v = strings.TrimSpace(v)
		if k != "" {
			kv[k] = v
		}
	}

	return kv
}
