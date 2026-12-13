package main

// dotenv.go loads .env values into the process environment before any
// command runs. Loaded values never override variables already present,
// so the shell and --scv-home keep priority over the file.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// resolveEnvFile returns the dotenv path and whether the caller named it
// explicitly. Order: --env-file, SCV_ENV_FILE, then the nearest .env found
// from the working directory upward.
func resolveEnvFile(explicit string) (string, bool) {
	if os.Getenv("SCV_NO_DOTENV") != "" {
		return "", false
	}
	if explicit != "" {
		return explicit, true
	}
	if v := os.Getenv("SCV_ENV_FILE"); v != "" {
		return v, true
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	for {
		p := filepath.Join(dir, ".env")
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// loadDotEnv sets KEY=VALUE pairs from path without overriding existing
// variables. It returns the number of variables set.
func loadDotEnv(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value = trimEnvValue(value)
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return n, err
		}
		n++
	}
	if err := scanner.Err(); err != nil {
		return n, fmt.Errorf("scan env file %s: %w", path, err)
	}
	return n, nil
}

// trimEnvValue strips an inline " #" comment, surrounding quotes, and
// whitespace. Values are never expanded.
func trimEnvValue(v string) string {
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	v = strings.TrimSpace(v)
	if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
		v = v[1 : len(v)-1]
	}
	return v
}
