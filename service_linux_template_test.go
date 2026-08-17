//go:build linux
// +build linux

package service

import (
	"bytes"
	"strings"
	"testing"
	"text/template"
)

func TestGetTemplateFunctions(t *testing.T) {
	fns := getTemplateFunctions()
	cmd := fns["cmd"].(func(string) string)
	cmdEscape := fns["cmdEscape"].(func(string) string)
	shquote := fns["shquote"].(func(string) string)
	shcmd := fns["shcmd"].(func(string, []string) string)
	join := fns["join"].(func([]string, string) string)
	concat := fns["concat"].(func([]string, []string) []string)

	if cmd(`a"b`) != `"a\"b"` {
		t.Fatalf("cmd escape failed")
	}
	if cmdEscape("a b") != "a\\x20b" {
		t.Fatalf("cmdEscape failed")
	}
	quoted := shquote("a b$\"'\\`")
	if quoted[0] != '"' || quoted[len(quoted)-1] != '"' {
		t.Fatalf("shquote should wrap with quotes, got %s", quoted)
	}
	for _, part := range []string{"\\$", "\\\"", "\\\\", "\\`"} {
		if !strings.Contains(quoted, part) {
			t.Fatalf("shquote missing escape %s in %s", part, quoted)
		}
	}
	if strings.Contains(quoted, "\\'") {
		t.Fatalf("shquote should not escape single quotes, got %s", quoted)
	}

	if join([]string{"a", "b"}, ":") != "a:b" {
		t.Fatalf("join failed")
	}

	merged := concat([]string{"a"}, []string{"b", "c"})
	if len(merged) != 3 || merged[0] != "a" || merged[2] != "c" {
		t.Fatalf("concat failed: %#v", merged)
	}

	if join([]string{"a", "b"}, ",") != "a,b" {
		t.Fatalf("join failed")
	}
	if strings.Join(concat([]string{"a"}, []string{"b", "c"}), "-") != "a-b-c" {
		t.Fatalf("concat failed")
	}

	cmdLine := shcmd("/opt/My App/bin", []string{"a b", "c$", "d\"e"})
	if !strings.HasPrefix(cmdLine, "exec ") || !strings.Contains(cmdLine, `\"/opt/My App/bin\"`) {
		t.Fatalf("shcmd should quote path, got %s", cmdLine)
	}
	for _, expect := range []string{"\\\"a b\\\"", "\\\"c\\$\\\"", "\\\"d\\\"e\\\""} {
		if !strings.Contains(cmdLine, expect) {
			t.Fatalf("shcmd escapes args incorrectly: %s", cmdLine)
		}
	}

	if join([]string{"a", "b", "a"}, " ") != "a b a" {
		t.Fatalf("join function failed")
	}

	kv := fns["kv"].(func(string, string) string)
	if kv("After", "network.target") != "After=network.target\n" {
		t.Fatalf("kv should end with newline, got %q", kv("After", "network.target"))
	}
	if got := kv("Type", "notify\nmore"); got != "Type=notify more\n" {
		t.Fatalf("kv should flatten value newlines, got %q", got)
	}
	if kv("", "x") != "" || kv("Type", "") != "" || kv("Type", "  ") != "" {
		t.Fatal("kv should skip empty key or value")
	}
}

func TestUpstartTemplateEnvAndSu(t *testing.T) {
	data := &struct {
		*Config
		Path            string
		HasKillStanza   bool
		HasSetUIDStanza bool
		LogOutput       bool
		LogDirectory    string
	}{
		Config: &Config{
			Name:        "svc",
			DisplayName: "demo",
			UserName:    "tester",
			EnvVars:     map[string]string{"PASSWORD": `p$ "x`},
		},
		Path:            "/usr/bin/app",
		HasKillStanza:   true,
		HasSetUIDStanza: false,
		LogOutput:       true,
		LogDirectory:    "/var/log",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("upstart").Funcs(getTemplateFunctions()).Parse(upstartScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	if strings.Contains(content, "/etc/sysconfig") {
		t.Fatalf("sysconfig fallback should be removed")
	}
	if !strings.Contains(content, `env PASSWORD="p\$ \"x"`) {
		t.Fatalf("env line missing or not escaped: %s", content)
	}
	if !strings.Contains(content, `su -p -s /bin/sh -c "exec \"/usr/bin/app\"" tester`) {
		t.Fatalf("su fallback missing: %s", content)
	}
}

func TestUpstartTemplateStructuredDeps(t *testing.T) {
	data := &struct {
		*Config
		Path            string
		HasKillStanza   bool
		HasSetUIDStanza bool
		LogOutput       bool
		LogDirectory    string
	}{
		Config: &Config{
			Name:        "svc",
			DisplayName: "demo",
			StructuredDeps: []Dependency{
				{Name: "network", Type: DependencyAfter},
				{Name: "db", Type: DependencyRequire},
				{Name: "metrics", Type: DependencyWant},
				{Name: "router", Type: DependencyBefore},
			},
		},
		Path:            "/usr/bin/app",
		HasKillStanza:   true,
		HasSetUIDStanza: true,
		LogOutput:       false,
		LogDirectory:    "/var/log",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("upstart").Funcs(getTemplateFunctions()).Parse(upstartScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	if !strings.Contains(content, "start on (started network and started db)") {
		t.Fatalf("structured deps not rendered: %s", content)
	}
	if strings.Contains(content, "filesystem or runlevel") {
		t.Fatalf("fallback start on should be replaced when deps present: %s", content)
	}
	if strings.Contains(content, "metrics") || strings.Contains(content, "router") {
		t.Fatalf("unsupported dep types should be ignored in start stanza: %s", content)
	}
}

func TestUpstartTemplateHooks(t *testing.T) {
	preScript := "echo $PATH\nprintf \"%s\" \"$CUSTOM\""
	postScript := "echo post cleanup && rm -f /tmp/demo.pid"
	data := &struct {
		*Config
		Path            string
		HasKillStanza   bool
		HasSetUIDStanza bool
		LogOutput       bool
		LogDirectory    string
	}{
		Config: &Config{
			Name:   "svc",
			Option: KeyValue{OptionPreStartScript: preScript, OptionPostStopScript: postScript},
		},
		Path:            "/opt/bin/app",
		HasKillStanza:   true,
		HasSetUIDStanza: true,
		LogOutput:       false,
		LogDirectory:    "/var/log",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("upstart").Funcs(getTemplateFunctions()).Parse(upstartScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	if !strings.Contains(content, "test -x /opt/bin/app || { stop; exit 0; }") {
		t.Fatalf("default pre-start check missing: %s", content)
	}
	if !strings.Contains(content, preScript) {
		t.Fatalf("pre-start hook not rendered raw: %s", content)
	}
	if !strings.Contains(content, "post-stop script") || !strings.Contains(content, postScript) {
		t.Fatalf("post-stop hook not rendered: %s", content)
	}
}

func TestSysvTemplateEnvAndUser(t *testing.T) {
	data := &struct {
		*Config
		Path         string
		LogDirectory string
	}{
		Config: &Config{
			Name:              "svc",
			DisplayName:       "demo",
			UserName:          "tester",
			AllowSudoFallback: true,
			EnvVars:           map[string]string{"TOKEN": "a b$"},
		},
		Path:         "/srv/bin/app",
		LogDirectory: "/var/log",
	}
	var buf bytes.Buffer
	tpl := template.Must(template.New("sysv").Funcs(getTemplateFunctions()).Parse(sysvScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	if !strings.Contains(content, `export TOKEN="a b\$"`) {
		t.Fatalf("export not quoted: %s", content)
	}
	wantStartStopDaemon := `start-stop-daemon --start --background --make-pidfile ` +
		`--pidfile "$pid_file" --chuid "$user_name"`
	if !strings.Contains(content, wantStartStopDaemon) {
		t.Fatalf("missing start-stop-daemon with chuid: %s", content)
	}
	if !strings.Contains(content, `su -p -s /bin/sh -c "$cmd >> \"$stdout_log\" 2>> \"$stderr_log\" & echo`) {
		t.Fatalf("missing su fallback: %s", content)
	}
}

func TestSysvTemplateStructuredDeps(t *testing.T) {
	data := &struct {
		*Config
		Path         string
		LogDirectory string
	}{
		Config: &Config{
			Name:        "svc",
			DisplayName: "demo",
			StructuredDeps: []Dependency{
				{Name: "network", Type: DependencyAfter},
				{Name: "db", Type: DependencyRequire},
				{Name: "dns", Type: DependencyWant},
				{Name: "logger", Type: DependencyBefore},
			},
		},
		Path:         "/srv/bin/app",
		LogDirectory: "/var/log",
	}
	var buf bytes.Buffer
	tpl := template.Must(template.New("sysv").Funcs(getTemplateFunctions()).Parse(sysvScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	if !strings.Contains(content, "# Required-Start: db") {
		t.Fatalf("require deps not rendered: %s", content)
	}
	if !strings.Contains(content, "# Should-Start: network dns") {
		t.Fatalf("after/want deps not rendered: %s", content)
	}
	if !strings.Contains(content, "# X-Start-Before: logger") {
		t.Fatalf("before deps not rendered: %s", content)
	}
	if !strings.HasPrefix(content, "#!/bin/sh") {
		t.Fatalf("shebang should remain first line: %q", content[:20])
	}
}

func TestOpenRCTemplateEnvAndUser(t *testing.T) {
	data := &struct {
		*Config
		Path         string
		LogDirectory string
	}{
		Config: &Config{
			Name:      "svc",
			UserName:  "openuser",
			EnvVars:   map[string]string{"K": `v$"`},
			Option:    KeyValue{},
			Arguments: []string{"--flag"},
		},
		Path:         "/usr/bin/daemon",
		LogDirectory: "/var/log",
	}
	var buf bytes.Buffer
	tpl := template.Must(template.New("openrc").Funcs(getTemplateFunctions()).Parse(openRCScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	for _, forbidden := range []string{
		"command=/usr/bin/daemoncommand_args",
		"command_args=\"--flag \"command_user",
		"name=$(basename",
	} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("openrc template has glued or legacy fragment %q: %s", forbidden, content)
		}
	}
	if !strings.Contains(content, `name="svc"`) {
		t.Fatalf("openrc should use stable service name, got: %s", content)
	}
	if !strings.Contains(content, `export K="v\$\""`) {
		t.Fatalf("openrc export missing or unescaped: %s", content)
	}
	if !strings.Contains(content, `command_user="openuser"`) {
		t.Fatalf("openrc command_user missing: %s", content)
	}
}

func TestOpenRCTemplateStructuredDeps(t *testing.T) {
	data := &struct {
		*Config
		Path         string
		LogDirectory string
	}{
		Config: &Config{
			Name: "svc",
			StructuredDeps: []Dependency{
				{Name: "net", Type: DependencyRequire},
				{Name: "db", Type: DependencyAfter},
				{Name: "cache", Type: DependencyWant},
				{Name: "prep", Type: DependencyBefore},
			},
			Dependencies: []string{"legacy after"},
		},
		Path:         "/usr/bin/daemon",
		LogDirectory: "/var/log",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("openrc").Funcs(getTemplateFunctions()).Parse(openRCScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	for _, forbidden := range []string{
		"depend() {need",
		"depend() {use",
		"depend() {before",
		"need netuse",
		"use db cachebefore",
	} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("openrc dependency directives must stay on separate lines; found %q in: %s", forbidden, content)
		}
	}
	if !strings.Contains(content, "depend() {\n") {
		t.Fatalf("depend function should open on its own line: %s", content)
	}
	if !strings.Contains(content, "need net") {
		t.Fatalf("need line missing: %s", content)
	}
	if !strings.Contains(content, "use db cache") {
		t.Fatalf("use line missing: %s", content)
	}
	if !strings.Contains(content, "before prep") {
		t.Fatalf("before line missing: %s", content)
	}
	if strings.Contains(content, "legacy after") {
		t.Fatalf("legacy dependencies should be ignored when StructuredDeps present: %s", content)
	}
}

func TestOpenRCTemplateLegacyDependencies(t *testing.T) {
	data := &struct {
		*Config
		Path         string
		LogDirectory string
	}{
		Config: &Config{
			Name:         "svc",
			Dependencies: []string{"need net", "use dns"},
		},
		Path:         "/usr/bin/daemon",
		LogDirectory: "/var/log",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("openrc").Funcs(getTemplateFunctions()).Parse(openRCScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}
	content := buf.String()
	for _, forbidden := range []string{
		"depend() {need",
		"depend() {use",
		"need netuse",
	} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("legacy openrc dependencies must stay on separate lines; found %q in: %s", forbidden, content)
		}
	}
	if !strings.Contains(content, "need net") || !strings.Contains(content, "use dns") {
		t.Fatalf("legacy dependencies missing: %s", content)
	}
}

func TestSystemdTemplateStructuredDeps(t *testing.T) {
	data := &struct {
		*Config
		Path                  string
		HasOutputFileSupport  bool
		ReloadSignal          string
		PIDFile               string
		LimitNOFILE           int
		Restart               string
		RestartSecOption      string
		RestartSecDefault     string
		SuccessExitStatus     string
		LogOutput             bool
		LogDirectory          string
		KillMode              string
		KillSignal            string
		TimeoutStopSec        string
		EnvFile               string
		StartLimitBurst       int
		StartLimitIntervalSec int
		ExecStartPre          []string
		ExecStartPost         []string
		ExecStopPost          []string
		OnFailureUnit         string
		WantedBy              string
		Type                  string
	}{
		Config: &Config{
			Name:        "svc",
			Description: "demo",
			StructuredDeps: []Dependency{
				{Name: "network.target", Type: DependencyAfter},
				{Name: "postgresql.service", Type: DependencyRequire},
				{Name: "redis.service", Type: DependencyWant},
				{Name: "auditd.service", Type: DependencyBefore},
				{Name: "network.target", Type: DependencyAfter},
			},
			Dependencies: []string{"After=legacy.service"},
		},
		Path:                  "/usr/bin/app",
		HasOutputFileSupport:  true,
		ReloadSignal:          "",
		PIDFile:               "",
		LimitNOFILE:           -1,
		Restart:               "",
		RestartSecOption:      "",
		RestartSecDefault:     "120s",
		SuccessExitStatus:     "",
		LogOutput:             false,
		LogDirectory:          "/var/log",
		KillMode:              "",
		KillSignal:            "",
		TimeoutStopSec:        "",
		EnvFile:               "",
		StartLimitBurst:       0,
		StartLimitIntervalSec: 0,
		ExecStartPre:          nil,
		ExecStartPost:         nil,
		ExecStopPost:          nil,
		OnFailureUnit:         "",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("systemd").Funcs(getTemplateFunctions()).Parse(systemdScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}

	content := buf.String()
	for _, expect := range []string{
		"ConditionFileIsExecutable=/usr/bin/app\n",
		"After=network.target\n",
		"Before=auditd.service\n",
		"Requires=postgresql.service\n",
		"Wants=redis.service\n",
	} {
		if !strings.Contains(content, expect) {
			t.Fatalf("missing newline-delimited %q in systemd template: %s", expect, content)
		}
	}
	for _, forbidden := range []string{
		"ConditionFileIsExecutable=/usr/bin/appAfter=",
		"After=network.targetBefore=",
		"Before=auditd.serviceRequires=",
		"Requires=postgresql.serviceWants=",
	} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("systemd dependency directives must stay on separate lines; found %q in: %s", forbidden, content)
		}
	}
	for _, expect := range []string{
		"After=network.target",
		"Requires=postgresql.service",
		"Wants=redis.service",
		"Before=auditd.service",
	} {
		if !strings.Contains(content, expect) {
			t.Fatalf("missing %s in systemd template: %s", expect, content)
		}
	}

	if strings.Contains(content, "legacy.service") {
		t.Fatalf("legacy Dependencies should be ignored when StructuredDeps present: %s", content)
	}

	if strings.Count(content, "After=network.target") != 1 {
		t.Fatalf("duplicated After entry in template: %s", content)
	}
	assertUnitKeysOnOwnLines(t, content)
}

func TestSystemdTemplateHooksAndOnFailure(t *testing.T) {
	data := &struct {
		*Config
		Path                  string
		HasOutputFileSupport  bool
		ReloadSignal          string
		PIDFile               string
		LimitNOFILE           int
		Restart               string
		RestartSecOption      string
		RestartSecDefault     string
		SuccessExitStatus     string
		LogOutput             bool
		LogDirectory          string
		KillMode              string
		KillSignal            string
		TimeoutStopSec        string
		EnvFile               string
		StartLimitBurst       int
		StartLimitIntervalSec int
		ExecStartPre          []string
		ExecStartPost         []string
		ExecStopPost          []string
		OnFailureUnit         string
		WantedBy              string
		Type                  string
	}{
		Config: &Config{
			Name:        "svc",
			Description: "demo",
		},
		Path:                  "/opt/demo",
		HasOutputFileSupport:  true,
		ReloadSignal:          "",
		PIDFile:               "",
		LimitNOFILE:           4096,
		Restart:               "",
		RestartSecOption:      "",
		RestartSecDefault:     "120s",
		SuccessExitStatus:     "",
		LogOutput:             true,
		LogDirectory:          "/var/log",
		KillMode:              "",
		KillSignal:            "",
		TimeoutStopSec:        "",
		EnvFile:               "",
		StartLimitBurst:       0,
		StartLimitIntervalSec: 0,
		ExecStartPre:          []string{"-/opt/pre-a.sh", "/opt/pre-b.sh --flag"},
		ExecStartPost:         []string{"/opt/post.sh"},
		ExecStopPost:          []string{"/opt/cleanup.sh", "-/opt/post-stop.sh --skip"},
		OnFailureUnit:         "alert@%n.service notify.service",
	}

	var buf bytes.Buffer
	tpl := template.Must(template.New("systemd").Funcs(getTemplateFunctions()).Parse(systemdScript))
	if err := tpl.Execute(&buf, data); err != nil {
		t.Fatalf("execute template: %v", err)
	}

	content := buf.String()
	for _, expect := range []string{
		"ExecStartPre=-/opt/pre-a.sh",
		"ExecStartPre=/opt/pre-b.sh --flag",
		"ExecStartPost=/opt/post.sh",
		"ExecStopPost=/opt/cleanup.sh",
		"ExecStopPost=-/opt/post-stop.sh --skip",
		"OnFailure=alert@%n.service notify.service",
		"ExecStartPre 钩子",
		"ExecStopPost 钩子",
		"StandardOutput=file:/var/log/svc.out",
		"StandardError=file:/var/log/svc.err",
		"LimitNOFILE=4096",
	} {
		if !strings.Contains(content, expect) {
			t.Fatalf("missing %q in systemd template: %s", expect, content)
		}
	}
	for _, forbidden := range []string{
		"notify.service[Service]",
		"StartLimitBurst=0",
		"ExecStartPre=/opt/pre-b.sh --flagExecStart=",
		"ExecStart=/opt/demo# ExecStartPost",
		"ExecStartPost=/opt/post.shStandardOutput",
		"StandardError=file:/var/log/svc.errLimitNOFILE",
		"ExecStopPost=/opt/cleanup.shExecStopPost=",
		"ExecStopPost=-/opt/post-stop.sh --skipEnvironment",
	} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("systemd template has glued directives; found %q in: %s", forbidden, content)
		}
	}

	if strings.Index(content, "ExecStartPre=-/opt/pre-a.sh") > strings.Index(content, "ExecStart=/opt/demo") {
		t.Fatalf("ExecStartPre should appear before ExecStart: %s", content)
	}
	assertUnitKeysOnOwnLines(t, content)
}

func assertUnitKeysOnOwnLines(t *testing.T, content string) {
	t.Helper()
	keys := []string{
		"Description", "ConditionFileIsExecutable", "After", "Before", "Requires", "Wants",
		"OnFailure", "StartLimitIntervalSec", "StartLimitBurst",
		"Type", "ExecStartPre", "ExecStart", "ExecStartPost", "RootDirectory",
		"WorkingDirectory", "User", "PIDFile", "StandardOutput", "StandardError",
		"LimitNOFILE", "Restart", "SuccessExitStatus", "RestartSec",
		"EnvironmentFile", "KillMode", "KillSignal", "TimeoutStopSec", "TimeoutStartSec",
		"ExecStopPost", "WantedBy",
	}
	for _, key := range keys {
		needle := key + "="
		from := 0
		for {
			i := strings.Index(content[from:], needle)
			if i < 0 {
				break
			}
			abs := from + i
			if abs > 0 && content[abs-1] != '\n' {
				lineStart := strings.LastIndex(content[:abs], "\n") + 1
				line := content[lineStart:]
				if nl := strings.IndexByte(line, '\n'); nl >= 0 {
					line = line[:nl]
				}
				if !strings.HasPrefix(strings.TrimSpace(line), "#") {
					t.Fatalf("%s= is not at start of a line (offset %d):\n%s", key, abs, content)
				}
			}
			from = abs + len(needle)
		}
	}
}
