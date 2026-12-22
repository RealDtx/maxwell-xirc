package config

import (
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type ServerConfig struct {
	Host   string `yaml:"host"`
	Port   int    `yaml:"port"`
	Prefix string `yaml:"prefix"`
}

type DatabaseConfig struct {
	Driver string `yaml:"driver"`
	Path   string `yaml:"path"`
	DSN    string `yaml:"dsn"`
}

type StorageConfig struct {
	MediaDir     string `yaml:"media_dir"`
	DownloadsDir string `yaml:"downloads_dir"`
	TempDir      string `yaml:"temp_dir"`
	MinFreeSpace string `yaml:"min_free_space"`
	// CategoriesFile is the library taxonomy config (library package).
	// Defaults to categories.yaml next to the --config file when empty.
	CategoriesFile string `yaml:"categories_file"`
}

type DownloadsConfig struct {
	MaxConcurrent int `yaml:"max_concurrent" json:"max_concurrent"`
	// OnMismatch decides what happens when a bot sends a different file than
	// the pack list promised: "delete" (don't download it) | "keep" (download,
	// leave it in downloads_dir unsorted).
	OnMismatch string `yaml:"on_mismatch" json:"on_mismatch"`
	// OnConflict decides what happens when a finished file's name is already
	// taken where it goes: "ask" | "keep_both" (save as "name (1).ext") |
	// "overwrite".
	OnConflict string `yaml:"on_conflict" json:"on_conflict"`
	// PassivePorts enables passive (reverse) DCC: when a bot offers port 0 we
	// listen on a port from this range ("50000-50010" or "50000") and the bot
	// connects to us. The range must be forwarded on the router. Empty = off.
	PassivePorts string `yaml:"passive_ports" json:"passive_ports"`
	// PublicIP is the address sent to bots for passive DCC: the router's WAN
	// IPv4 or a DynDNS hostname resolving to it. Empty = auto-detect via
	// public IP services, then OpenDNS.
	PublicIP string `yaml:"public_ip" json:"public_ip"`
}

type PatternConfig struct {
	Name         string         `yaml:"name"`
	Regex        string         `yaml:"regex"`
	FieldMapping map[string]int `yaml:"field_mapping"`
	Priority     int            `yaml:"priority"`
	Tags         []string       `yaml:"tags"`
}

// MaintenanceConfig controls the background job that prunes stale
// search_results rows and caps the self-collected file index so both stay
// bounded instead of growing forever.
type MaintenanceConfig struct {
	SearchResultRetentionDays int `yaml:"search_result_retention_days" json:"search_result_retention_days"`
	IndexMaxFiles             int `yaml:"index_max_files" json:"index_max_files"`
	IntervalHours             int `yaml:"interval_hours" json:"interval_hours"`
	// StartTime anchors the cleanup schedule: local "HH:MM", then every
	// IntervalHours until the next day's StartTime. Empty = counted from
	// server start.
	StartTime string `yaml:"start_time" json:"start_time"`
	// Index expiry (entries older than their realm's index_expiry_days):
	// same schedule model. IntervalHours 0 = never.
	IndexExpiryStartTime     string `yaml:"index_expiry_start_time" json:"index_expiry_start_time"`
	IndexExpiryIntervalHours int    `yaml:"index_expiry_interval_hours" json:"index_expiry_interval_hours"`
}

type AuthConfig struct {
	// TrustedNetworks are CIDRs whose clients skip login. Empty = always log in.
	TrustedNetworks []string `yaml:"trusted_networks" json:"trusted_networks"`
	// TrustedRole is the role granted to trusted-network clients: admin|user.
	TrustedRole string `yaml:"trusted_role" json:"trusted_role"`
	// TrustedProxies are peers whose X-Forwarded-For/-Proto headers are believed.
	TrustedProxies []string `yaml:"trusted_proxies" json:"trusted_proxies"`
	// AllowedHosts are further host names under which trusted-network clients
	// (and the Docker host's browser) skip login. IPs and local names (nas, *.local, *.lan, …) always count.
	AllowedHosts []string `yaml:"allowed_hosts" json:"allowed_hosts"`
}

// UIConfig holds web UI behaviour defaults.
type UIConfig struct {
	// HelpDefault controls whether in-app help blocks start open:
	// first_time (until closed once per browser) | always | never.
	HelpDefault string `yaml:"help_default" json:"help_default"`
}

type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Database    DatabaseConfig    `yaml:"database"`
	Storage     StorageConfig     `yaml:"storage"`
	Downloads   DownloadsConfig   `yaml:"downloads"`
	Patterns    []PatternConfig   `yaml:"patterns"`
	Maintenance MaintenanceConfig `yaml:"maintenance"`
	Auth        AuthConfig        `yaml:"auth"`
	UI          UIConfig          `yaml:"ui"`
	Discovery   DiscoveryConfig   `yaml:"discovery"`
}

// DiscoveryConfig tunes channel discovery (scanning a server's channel list
// for xdcc channels). Stay seconds: how long to remain in each joined
// channel to observe it; 0 means part as soon as the join burst (topic,
// NAMES, join notices) is over — the channel is still joined.
type DiscoveryConfig struct {
	Keywords              []string `yaml:"keywords" json:"keywords"`
	NormalStaySeconds     int      `yaml:"normal_stay_seconds" json:"normal_stay_seconds"`
	AggressiveStaySeconds int      `yaml:"aggressive_stay_seconds" json:"aggressive_stay_seconds"`
}

// EditableStorage is the part of storage the admin UI may change at runtime.
type EditableStorage struct {
	DownloadsDir string `yaml:"downloads_dir" json:"downloads_dir"`
	TempDir      string `yaml:"temp_dir" json:"temp_dir"`
	MinFreeSpace string `yaml:"min_free_space" json:"min_free_space"`
}

// Editable is the subset of Config the admin settings page edits and the
// server applies live. Server and database settings are deliberately absent.
type Editable struct {
	Storage     EditableStorage   `yaml:"storage" json:"storage"`
	Downloads   DownloadsConfig   `yaml:"downloads" json:"downloads"`
	Maintenance MaintenanceConfig `yaml:"maintenance" json:"maintenance"`
	Auth        AuthConfig        `yaml:"auth" json:"auth"`
	UI          UIConfig          `yaml:"ui" json:"ui"`
	Discovery   DiscoveryConfig   `yaml:"discovery" json:"discovery"`
}

func (c *Config) Editable() Editable {
	return Editable{
		Storage:     EditableStorage{c.Storage.DownloadsDir, c.Storage.TempDir, c.Storage.MinFreeSpace},
		Downloads:   c.Downloads,
		Maintenance: c.Maintenance,
		// Cloned so decoding a request onto the result can't write into the
		// live config's backing arrays.
		Auth:      AuthConfig{slices.Clone(c.Auth.TrustedNetworks), c.Auth.TrustedRole, slices.Clone(c.Auth.TrustedProxies), slices.Clone(c.Auth.AllowedHosts)},
		UI:        c.UI,
		Discovery: DiscoveryConfig{slices.Clone(c.Discovery.Keywords), c.Discovery.NormalStaySeconds, c.Discovery.AggressiveStaySeconds},
	}
}

func (c *Config) ApplyEditable(e Editable) {
	c.Storage.DownloadsDir, c.Storage.TempDir, c.Storage.MinFreeSpace = e.Storage.DownloadsDir, e.Storage.TempDir, e.Storage.MinFreeSpace
	c.Downloads, c.Maintenance, c.Auth = e.Downloads, e.Maintenance, e.Auth
	c.UI = e.UI
	c.Discovery = e.Discovery
}

// EnvLockedKeys lists the dotted yaml keys of Editable whose XIRC_* override
// is set: a value saved from the UI would be replaced by the env var on the
// next start, so the UI shows these read-only.
func EnvLockedKeys() []string {
	var out []string
	t := reflect.TypeOf(Editable{})
	for i := 0; i < t.NumField(); i++ {
		sec := t.Field(i)
		secName := strings.Split(sec.Tag.Get("yaml"), ",")[0]
		for j := 0; j < sec.Type.NumField(); j++ {
			key := strings.Split(sec.Type.Field(j).Tag.Get("yaml"), ",")[0]
			if _, ok := os.LookupEnv("XIRC_" + strings.ToUpper(secName) + "_" + strings.ToUpper(key)); ok {
				out = append(out, secName+"."+key)
			}
		}
	}
	return out
}

func defaults() Config {
	return Config{
		Server: ServerConfig{
			Host: "127.0.0.1",
			Port: 8085,
		},
		Database: DatabaseConfig{
			Driver: "sqlite",
			Path:   "./data/maxwell-irc.db",
		},
		Storage: StorageConfig{
			MediaDir:     "/srv/dlna/media",
			DownloadsDir: "/srv/downloads",
			MinFreeSpace: "1GB",
		},
		Downloads: DownloadsConfig{
			MaxConcurrent: 3,
			OnMismatch:    "delete",
			OnConflict:    "ask",
		},
		Maintenance: MaintenanceConfig{
			SearchResultRetentionDays: 14,
			IndexMaxFiles:             200000,
			IntervalHours:             6,
			IndexExpiryStartTime:      "04:00",
			IndexExpiryIntervalHours:  24,
		},
		Auth: AuthConfig{
			TrustedRole:    "admin",
			TrustedProxies: []string{"127.0.0.1/32", "::1/128"},
		},
		UI:        UIConfig{HelpDefault: "first_time"},
		Discovery: DiscoveryConfig{AggressiveStaySeconds: 1800},
	}
}

func Load(path string) (*Config, error) {
	cfg := defaults()

	data, err := ioutil.ReadFile(path)
	switch {
	case os.IsNotExist(err):
		log.Printf("config: %s not found, using defaults + environment", path)
	case err != nil:
		return nil, fmt.Errorf("reading config file: %w", err)
	default:
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, fmt.Errorf("parsing config file: %w", err)
		}
	}

	applyEnvOverrides(&cfg)
	// Unset temp_dir follows downloads_dir, so moving downloads (wizard,
	// hand edit) doesn't leave temp behind on an unwritable default.
	if cfg.Storage.TempDir == "" {
		cfg.Storage.TempDir = filepath.Join(cfg.Storage.DownloadsDir, ".tmp")
	}

	return &cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	applyEnvToStruct(reflect.ValueOf(cfg).Elem(), "XIRC")
}

func applyEnvToStruct(v reflect.Value, prefix string) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := v.Field(i)
		fieldType := t.Field(i)

		name := strings.Split(fieldType.Tag.Get("yaml"), ",")[0]
		if name == "" || name == "-" {
			name = fieldType.Name
		}
		envKey := prefix + "_" + strings.ToUpper(name)

		if field.Kind() == reflect.Struct {
			applyEnvToStruct(field, envKey)
			continue
		}

		envVal, ok := os.LookupEnv(envKey)
		if !ok {
			continue
		}

		switch field.Kind() {
		case reflect.String:
			field.SetString(envVal)
		case reflect.Int:
			if n, err := strconv.Atoi(envVal); err == nil {
				field.SetInt(int64(n))
			}
		case reflect.Bool:
			if b, err := strconv.ParseBool(envVal); err == nil {
				field.SetBool(b)
			}
		case reflect.Slice:
			if field.Type().Elem().Kind() == reflect.String {
				var parts []string
				for _, p := range strings.Split(envVal, ",") {
					if p = strings.TrimSpace(p); p != "" {
						parts = append(parts, p)
					}
				}
				field.Set(reflect.ValueOf(parts))
			}
		}
	}
}
