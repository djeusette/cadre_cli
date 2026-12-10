// Package config reads and writes the cadre CLI's per-user configuration.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Login is one organization's stored sign-in.
type Login struct {
	Organization string `json:"organization"`
	URL          string `json:"url"`
	APIKey       string `json:"api_key"`
	Email        string `json:"email"`
}

// Config is the content of the config file: a server and one login per
// organization on it.
type Config struct {
	Server string  `json:"server,omitempty"`
	Logins []Login `json:"logins,omitempty"`
	// Legacy is a stored single login, read from the old url, api_key and
	// email keys when the file has no logins. Save never writes it.
	Legacy *Login `json:"-"`

	// URL, APIKey and Email hold the old single login until the commands move
	// to Logins.
	URL    string `json:"-"`
	APIKey string `json:"-"`
	Email  string `json:"-"`
}

// file is the config file's JSON shape. Its old keys are written only while
// the old fields are set.
type file struct {
	Server string  `json:"server,omitempty"`
	Logins []Login `json:"logins,omitempty"`
	URL    string  `json:"url,omitempty"`
	APIKey string  `json:"api_key,omitempty"`
	Email  string  `json:"email,omitempty"`
}

// Path returns the config file location: $CADRE_CONFIG_DIR/config.json, else
// $XDG_CONFIG_HOME/cadre/config.json, else $HOME/.config/cadre/config.json.
func Path(getenv func(string) string) (string, error) {
	if dir := getenv("CADRE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "config.json"), nil
	}
	if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "cadre", "config.json"), nil
	}
	home := getenv("HOME")
	if home == "" {
		return "", errors.New("cannot locate the config directory: neither CADRE_CONFIG_DIR, XDG_CONFIG_HOME nor HOME is set")
	}
	return filepath.Join(home, ".config", "cadre", "config.json"), nil
}

// Find returns the login stored for the organization slug.
func (c Config) Find(slug string) (Login, bool) {
	for _, l := range c.Logins {
		if l.Organization == slug {
			return l, true
		}
	}
	return Login{}, false
}

// Put stores l under its organization on server. A login for another server
// empties the list first, and Put then reports replaced.
func (c *Config) Put(server string, l Login) (replaced bool) {
	if c.Server != server {
		replaced = len(c.Logins) > 0
		c.Server = server
		c.Logins = nil
	}
	for i := range c.Logins {
		if c.Logins[i].Organization == l.Organization {
			c.Logins[i] = l
			return replaced
		}
	}
	c.Logins = append(c.Logins, l)
	return replaced
}

// Slugs returns the organizations with a login, sorted.
func (c Config) Slugs() []string {
	slugs := make([]string, 0, len(c.Logins))
	for _, l := range c.Logins {
		slugs = append(slugs, l.Organization)
	}
	sort.Strings(slugs)
	return slugs
}

// Load reads the config at path. A missing file gives a zero Config.
// A file with url and api_key and no logins fills Legacy.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}

	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	c := Config{Server: f.Server, Logins: f.Logins, URL: f.URL, APIKey: f.APIKey, Email: f.Email}
	if len(f.Logins) == 0 && (f.URL != "" || f.APIKey != "") {
		c.Legacy = &Login{URL: f.URL, APIKey: f.APIKey, Email: f.Email}
	}
	return c, nil
}

// Save writes c to path atomically, with the directory at 0700 and the file at 0600.
func Save(path string, c Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(file{Server: c.Server, Logins: c.Logins, URL: c.URL, APIKey: c.APIKey, Email: c.Email}, "", "  ")
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// BaseURL is the server `cadre login --url` stored, without a trailing slash,
// or "" before any login. Nothing else sets or overrides it.
func BaseURL(c Config) string {
	return strings.TrimRight(c.URL, "/")
}
