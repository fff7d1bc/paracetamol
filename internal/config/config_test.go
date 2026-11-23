package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paracetamol/internal/project"
)

func TestLoadDecodesCompleteConfiguration(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "host.toml")
	contents := `[storage]
data_dir = "/srv/ai"

[gateway]
applications = ["llama-cpp"]
profile = "strix-halo"
render_nodes = ["/dev/dri/renderD128"]
listen = "192.0.2.10"
port = 18080
startup_timeout = "45m"
api_key_file = "/etc/paracetamol/server.key"

[gateway.client]
url = "https://gateway.example.test:7443/v1/"
api_key_file = "/etc/paracetamol/client.key"

[gateway.llama-cpp]
backend = "vulkan"
models_max = 2
slots = 3

[gateway.statistics]
enabled = false
retention_days = 180
`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	configuration, err := Load(map[string]string{}, Selection{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if !configuration.Loaded || configuration.Path != path || configuration.Storage.DataDir == nil || *configuration.Storage.DataDir != "/srv/ai" {
		t.Fatalf("configuration=%#v", configuration)
	}
	if !reflect.DeepEqual(configuration.Gateway.Applications, []string{"llama-cpp"}) ||
		configuration.Gateway.APIKeyFile == nil || *configuration.Gateway.APIKeyFile != "/etc/paracetamol/server.key" ||
		configuration.Gateway.Client.APIKeyFile == nil || *configuration.Gateway.Client.APIKeyFile != "/etc/paracetamol/client.key" ||
		!reflect.DeepEqual(configuration.Gateway.RenderNodes, []string{"/dev/dri/renderD128"}) ||
		!reflect.DeepEqual(configuration.Gateway.Listen, []string{"192.0.2.10"}) ||
		configuration.Gateway.Client.URL == nil || *configuration.Gateway.Client.URL != "https://gateway.example.test:7443/v1/" ||
		configuration.Gateway.LlamaCPP.ModelsMax == nil || *configuration.Gateway.LlamaCPP.ModelsMax != 2 ||
		configuration.Gateway.LlamaCPP.Slots == nil || *configuration.Gateway.LlamaCPP.Slots != 3 {
		t.Fatalf("gateway=%#v", configuration.Gateway)
	}
	if configuration.Gateway.Statistics.Enabled == nil || *configuration.Gateway.Statistics.Enabled || configuration.Gateway.Statistics.RetentionDays == nil || *configuration.Gateway.Statistics.RetentionDays != 180 {
		t.Fatalf("statistics=%#v", configuration.Gateway.Statistics)
	}
}

func TestLoadDecodesSupportedTOMLForms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	contents := `# Leading comments and comments after values are supported.
[storage] # storage comment
data_dir = '/srv/ai#literal'

[gateway]
applications = ["llama-cpp",] # array comment
profile = "strix\u002dhalo"
render_nodes = ["/dev/dri/renderD128=primary", 'literal#node', "quoted\"name",]
listen = "127.0.0.1"
port = 7_455
startup_timeout = "30m"

[gateway.llama-cpp]
backend = 'rocm'
models_max = +2
`
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	configuration, err := Load(map[string]string{}, Selection{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if configuration.Storage.DataDir == nil || *configuration.Storage.DataDir != "/srv/ai#literal" ||
		!reflect.DeepEqual(configuration.Gateway.Applications, []string{"llama-cpp"}) ||
		configuration.Gateway.Profile == nil || *configuration.Gateway.Profile != "strix-halo" ||
		!reflect.DeepEqual(configuration.Gateway.RenderNodes, []string{"/dev/dri/renderD128=primary", "literal#node", `quoted"name`}) ||
		configuration.Gateway.Port == nil || *configuration.Gateway.Port != 7455 ||
		configuration.Gateway.LlamaCPP.Backend == nil || *configuration.Gateway.LlamaCPP.Backend != "rocm" ||
		configuration.Gateway.LlamaCPP.ModelsMax == nil || *configuration.Gateway.LlamaCPP.ModelsMax != 2 {
		t.Fatalf("configuration=%#v", configuration)
	}
}

func TestLoadDecodesGatewayListenAddresses(t *testing.T) {
	for name, test := range map[string]struct {
		value string
		want  []string
	}{
		"single IPv4":   {`"192.0.2.10"`, []string{"192.0.2.10"}},
		"single IPv6":   {`'2001:db8::1'`, []string{"2001:db8::1"}},
		"multiple":      {`["192.0.2.10", '2001:db8::1',]`, []string{"192.0.2.10", "2001:db8::1"}},
		"empty":         {`[]`, []string{}},
		"mapped IPv4":   {`["::ffff:192.0.2.10"]`, []string{"::ffff:192.0.2.10"}},
		"loopback IPv6": {`["::1"]`, []string{"::1"}},
		"wildcard IPv4": {`["0.0.0.0"]`, []string{"0.0.0.0"}},
		"wildcard IPv6": {`["::"]`, []string{"::"}},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte("[gateway]\nlisten = "+test.value+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			configuration, err := Load(map[string]string{}, Selection{Path: path})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(configuration.Gateway.Listen, test.want) {
				t.Fatalf("listen=%#v, want %#v", configuration.Gateway.Listen, test.want)
			}
		})
	}
}

func TestLoadRejectsUnknownAndInvalidSettings(t *testing.T) {
	for name, test := range map[string]struct {
		contents string
		contains string
	}{
		"retired application": {"[gateway]\napplications = ['dwarfstar']\n", "supports llama-cpp or gufo"},
		"retired section":     {"[gateway.dwarfstar]\n", "unknown configuration section"},
		"unknown section":     {"[other]\n", "unknown configuration section"},
		"unknown setting":     {"[gateway]\nmodelz_max = 2\n", "unknown configuration setting"},
		"removed mixed math":  {"[gateway.llama-cpp]\nqwen4exp_math = 'mixed'\n", "unknown configuration setting"},
		"outside section":     {"port = 7455\n", "outside a configuration section"},
		"data path":           {"[storage]\ndata_dir = 'relative'\n", "non-empty absolute path"},
		"port range":          {"[gateway]\nport = 70000\n", "between 1 and 65535"},
		"listen hostname":     {"[gateway]\nlisten = 'gateway.example.test'\n", "IPv4 or IPv6 address"},
		"listen empty string": {"[gateway]\nlisten = ''\n", "IPv4 or IPv6 address"},
		"listen empty item":   {"[gateway]\nlisten = ['192.0.2.10', '']\n", "IPv4 or IPv6 address"},
		"listen invalid item": {"[gateway]\nlisten = ['192.0.2.10', 'gateway.example.test']\n", "IPv4 or IPv6 address"},
		"listen IPv4 port":    {"[gateway]\nlisten = '192.0.2.10:7455'\n", "IPv4 or IPv6 address"},
		"listen IPv6 port":    {"[gateway]\nlisten = '[2001:db8::1]:7455'\n", "IPv4 or IPv6 address"},
		"listen IPv6 zone":    {"[gateway]\nlisten = 'fe80::1%eth0'\n", "IPv4 or IPv6 address"},
		"listen whitespace":   {"[gateway]\nlisten = [' 192.0.2.10']\n", "IPv4 or IPv6 address"},
		"listen numeric item": {"[gateway]\nlisten = [1]\n", "quoted string"},
		"listen wrong type":   {"[gateway]\nlisten = true\n", "quoted string"},
		"listen multiline":    {"[gateway]\nlisten = [\n'192.0.2.10',\n]\n", "one-line string array"},
		"models range":        {"[gateway.llama-cpp]\nmodels_max = 0\n", "at least 1"},
		"slots zero":          {"[gateway.llama-cpp]\nslots = 0\n", "between 1 and 64"},
		"slots overflow":      {"[gateway.llama-cpp]\nslots = 65\n", "between 1 and 64"},
		"slots type":          {"[gateway.llama-cpp]\nslots = '4'\n", "decimal integer"},
		"stats bool":          {"[gateway.statistics]\nenabled = 'false'\n", "boolean"},
		"stats bool case":     {"[gateway.statistics]\nenabled = True\n", "boolean"},
		"stats bool integer":  {"[gateway.statistics]\nenabled = 1\n", "boolean"},
		"stats days type":     {"[gateway.statistics]\nretention_days = '90'\n", "decimal integer"},
		"stats days small":    {"[gateway.statistics]\nretention_days = 29\n", "between 30 and 365"},
		"stats days large":    {"[gateway.statistics]\nretention_days = 366\n", "between 30 and 365"},
		"client scheme":       {"[gateway.client]\nurl = 'ftp://example.test/v1'\n", "credential-free HTTP(S)"},
		"server key path":     {"[gateway]\napi_key_file = ''\n", "non-empty absolute path"},
		"client key path":     {"[gateway.client]\napi_key_file = 'relative'\n", "non-empty absolute path"},
		"key type":            {"[gateway]\napi_key_file = 123\n", "quoted string"},
		"client credentials":  {"[gateway.client]\nurl = 'http://user@example.test/v1'\n", "credential-free HTTP(S)"},
		"client path":         {"[gateway.client]\nurl = 'http://example.test/other'\n", "path must be /v1"},
		"client query":        {"[gateway.client]\nurl = 'http://example.test/v1?key=value'\n", "credential-free HTTP(S)"},
		"invalid type":        {"[gateway]\nport = '8080'\n", "decimal integer"},
		"duplicate setting":   {"[gateway]\nport = 8080\nport = 8081\n", "duplicate configuration setting"},
		"duplicate section":   {"[gateway]\n[gateway]\n", "duplicate configuration section"},
		"malformed section":   {"[gateway\n", "malformed configuration section"},
		"array section":       {"[[gateway]]\n", "malformed configuration section"},
		"missing value":       {"[gateway]\nport =\n", "expected key = value"},
		"unquoted string":     {"[gateway]\nprofile = auto\n", "quoted string"},
		"unsupported escape":  {"[gateway]\nprofile = \"a\\x62\"\n", "unsupported escape sequence"},
		"unterminated string": {"[gateway]\nprofile = \"auto\n", "unterminated quoted value"},
		"numeric array item":  {"[gateway]\napplications = [1]\n", "quoted string"},
		"missing array comma": {"[gateway]\napplications = [\"llama-cpp\" \"llama-cpp\"]\n", "comma"},
		"multiline array":     {"[gateway]\napplications = [\n  \"llama-cpp\",\n]\n", "one-line string array"},
		"leading zero":        {"[gateway]\nport = 07455\n", "leading zero"},
		"bad separator":       {"[gateway]\nport = 7__455\n", "decimal integer"},
		"dotted assignment":   {"[gateway]\nllama-cpp.models_max = 2\n", "unknown configuration setting"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(test.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(map[string]string{}, Selection{Path: path}); err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Fatalf("error=%v, want substring %q", err, test.contains)
			}
		})
	}
}

func TestLoadRejectsInvalidUTF8(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte{'[', 'g', 'a', 't', 'e', 'w', 'a', 'y', ']', '\n', 0xff}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(map[string]string{}, Selection{Path: path}); err == nil || !strings.Contains(err.Error(), "not valid UTF-8") {
		t.Fatalf("error=%v", err)
	}
}

func TestLoadRejectsNonRegularAndOversizedFiles(t *testing.T) {
	root := t.TempDir()
	if _, err := Load(map[string]string{}, Selection{Path: root}); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory error=%v", err)
	}
	path := filepath.Join(root, "large.toml")
	if err := os.WriteFile(path, []byte(strings.Repeat("#", maxFileSize+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(map[string]string{}, Selection{Path: path}); err == nil || !strings.Contains(err.Error(), "unexpectedly large") {
		t.Fatalf("large error=%v", err)
	}
}

func TestLoadTreatsEverySettingAsOptional(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[storage]\n[gateway]\n[gateway.client]\n[gateway.llama-cpp]\n[gateway.statistics]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configuration, err := Load(map[string]string{}, Selection{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if !configuration.Loaded || configuration.Storage.DataDir != nil || configuration.Gateway.Profile != nil || configuration.Gateway.Listen != nil || configuration.Gateway.LlamaCPP.Backend != nil || configuration.Gateway.Statistics.Enabled != nil || configuration.Gateway.Statistics.RetentionDays != nil {
		t.Fatalf("configuration=%#v", configuration)
	}
}

func TestDefaultDataDirUsesConfiguration(t *testing.T) {
	root := t.TempDir()
	configuration := filepath.Join(root, "config", "paracetamol")
	if err := os.MkdirAll(configuration, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configuration, "config.toml"), []byte("[storage]\ndata_dir = '/srv/ai'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := DefaultDataDir(map[string]string{"HOME": root, "XDG_CONFIG_HOME": filepath.Join(root, "config")})
	if err != nil {
		t.Fatal(err)
	}
	if got != "/srv/ai" {
		t.Fatalf("data dir = %q", got)
	}
}

func TestDefaultContentsIsCompleteAndRunnable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, DefaultContents("/srv/paracetamol"), 0o600); err != nil {
		t.Fatal(err)
	}
	configuration, err := Load(map[string]string{}, Selection{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if configuration.Storage.DataDir == nil || *configuration.Storage.DataDir != "/srv/paracetamol" ||
		configuration.Gateway.Profile == nil || *configuration.Gateway.Profile != "auto" ||
		configuration.Gateway.Applications == nil || len(configuration.Gateway.Applications) != 0 ||
		configuration.Gateway.RenderNodes == nil || len(configuration.Gateway.RenderNodes) != 0 ||
		!reflect.DeepEqual(configuration.Gateway.Listen, []string{DefaultListen}) ||
		configuration.Gateway.Port == nil || *configuration.Gateway.Port != DefaultGatewayPort ||
		configuration.Gateway.Client.URL == nil || *configuration.Gateway.Client.URL != DefaultGatewayURL ||
		configuration.Gateway.LlamaCPP.Backend == nil || *configuration.Gateway.LlamaCPP.Backend != "rocm" ||
		configuration.Gateway.LlamaCPP.Slots == nil || *configuration.Gateway.LlamaCPP.Slots != DefaultLlamaSlots {
		t.Fatalf("configuration=%#v", configuration)
	}
	if configuration.Gateway.Statistics.Enabled == nil || !*configuration.Gateway.Statistics.Enabled || configuration.Gateway.Statistics.RetentionDays == nil || *configuration.Gateway.Statistics.RetentionDays != DefaultStatisticsRetentionDays {
		t.Fatalf("statistics defaults=%#v", configuration.Gateway.Statistics)
	}
}

func TestTrackedExampleLoads(t *testing.T) {
	root, err := project.Root()
	if err != nil {
		t.Fatal(err)
	}
	configuration, err := Load(map[string]string{}, Selection{Path: filepath.Join(root, "config.example.toml")})
	if err != nil {
		t.Fatal(err)
	}
	if !configuration.Loaded || configuration.Storage.DataDir != nil || configuration.Gateway.Applications == nil || configuration.Gateway.RenderNodes == nil || configuration.Gateway.Port == nil || *configuration.Gateway.Port != DefaultGatewayPort ||
		configuration.Gateway.LlamaCPP.Slots == nil || *configuration.Gateway.LlamaCPP.Slots != DefaultLlamaSlots {
		t.Fatalf("configuration=%#v", configuration)
	}
}

func TestGatewayDefaultsAgree(t *testing.T) {
	if DefaultGatewayPort != 7455 || DefaultGatewayURL != "http://127.0.0.1:7455/v1" {
		t.Fatalf("port=%d URL=%q", DefaultGatewayPort, DefaultGatewayURL)
	}
	if DefaultLlamaSlots != 4 {
		t.Fatalf("request slots=%d", DefaultLlamaSlots)
	}
}

func TestGatewayClientURLPrecedenceAndNormalization(t *testing.T) {
	configured := "http://configured.example.test:7455/v1/"
	configuration := Configuration{Gateway: GatewayConfiguration{Client: GatewayClientConfiguration{URL: &configured}}}
	environment := map[string]string{"PARACETAMOL_GATEWAY_URL": "http://environment.example.test:7455/v1"}
	for name, test := range map[string]struct {
		flag          string
		environment   map[string]string
		configuration Configuration
		want          string
	}{
		"flag":          {"https://flag.example.test/v1/", environment, configuration, "https://flag.example.test/v1"},
		"environment":   {"", environment, configuration, "http://environment.example.test:7455/v1"},
		"configuration": {"", nil, configuration, "http://configured.example.test:7455/v1"},
		"default":       {"", nil, Configuration{}, DefaultGatewayURL},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := SelectGatewayClientURL(test.flag, test.environment, test.configuration)
			if err != nil || got != test.want {
				t.Fatalf("URL=%q err=%v want=%q", got, err, test.want)
			}
		})
	}
}

func TestNormalizeGatewayURLRejectsUnsafeOrAmbiguousEndpoints(t *testing.T) {
	for _, value := range []string{
		"", "gateway.test:7455/v1", "ftp://gateway.test/v1", "http://user@gateway.test/v1",
		"http://gateway.test/other", "http://gateway.test/v1?", "http://gateway.test/v1#fragment",
		"http://gateway.test:/v1", "http://gateway.test:0/v1", "http://gateway.test:65536/v1",
		"http://gateway.test/%76%31", "http://gateway.test/v1\u00a0",
	} {
		if _, err := NormalizeGatewayURL(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
}

func TestExplicitMissingConfigurationFailsWhileDefaultIsOptional(t *testing.T) {
	root := t.TempDir()
	environment := map[string]string{"HOME": root}
	if configuration, err := Load(environment, Selection{}); err != nil || configuration.Loaded {
		t.Fatalf("optional configuration=%#v err=%v", configuration, err)
	}
	_, err := Load(environment, Selection{Path: filepath.Join(root, "missing.toml")})
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("explicit error=%v", err)
	}
}

func TestDisabledConfigurationBypassesXDGFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "paracetamol", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[broken]\nvalue = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	configuration, err := Load(map[string]string{"HOME": root, "XDG_CONFIG_HOME": root}, Selection{Disabled: true})
	if err != nil || configuration.Loaded {
		t.Fatalf("configuration=%#v err=%v", configuration, err)
	}
}

func TestValidateListenAddressDoesNotResolveNames(t *testing.T) {
	if err := ValidateListenAddress("gateway.test"); err == nil {
		t.Fatal("hostname unexpectedly accepted")
	}
	if err := ValidateListenAddress("0.0.0.0"); err != nil {
		t.Fatalf("IPv4 rejected: %v", err)
	}
}
