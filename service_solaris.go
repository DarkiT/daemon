// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

package service

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"
)

const maxPathSize = 32 * 1024

const version = "solaris-smf"

type solarisSystem struct{}

func (solarisSystem) String() string {
	return version
}

func (solarisSystem) Detect() bool {
	return true
}

func (solarisSystem) Interactive() bool {
	return interactive
}

func (solarisSystem) New(i Interface, c *Config) (Service, error) {
	s := &solarisService{
		i:      i,
		Config: c,

		Prefix: c.Option.string(optionPrefix, optionPrefixDefault),
	}

	return s, nil
}

func init() {
	ChooseSystem(solarisSystem{})
}

var interactive = false

func init() {
	var err error
	interactive, err = isInteractive()
	if err != nil {
		panic(err)
	}
}

func isInteractive() (bool, error) {
	// The PPid of a service process be 1 / init.
	return os.Getppid() != 1, nil
}

type solarisService struct {
	i Interface
	*Config

	Prefix string
}

func (s *solarisService) String() string {
	if len(s.DisplayName) > 0 {
		return s.DisplayName
	}
	return s.Name
}

func (s *solarisService) Platform() string {
	return version
}

func (s *solarisService) template() *template.Template {
	functions := template.FuncMap{
		"bool": func(v bool) string {
			if v {
				return "true"
			}
			return "false"
		},
	}

	customConfig := s.Option.string(optionSysvScript, "")

	if customConfig != "" {
		return template.Must(template.New("").Funcs(functions).Parse(customConfig))
	} else {
		return template.Must(template.New("").Funcs(functions).Parse(manifest))
	}
}

func (s *solarisService) methodScriptPath() string {
	prefix := strings.Trim(strings.NewReplacer("/", "-", ":", "-").Replace(s.Prefix), "-")
	if prefix == "" {
		prefix = optionPrefixDefault
	}

	return filepath.Join("/lib/svc/method", prefix+"-"+s.Config.Name)
}

func solarisShellCommand(path string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuote(path))
	for _, arg := range args {
		parts = append(parts, shellQuote(arg))
	}

	return "exec " + strings.Join(parts, " ")
}

func (s *solarisService) methodTemplate() *template.Template {
	return template.Must(template.New("solaris-method").Funcs(template.FuncMap{
		"shquote": shellQuote,
	}).Parse(solarisMethodScript))
}

func (s *solarisService) configPath() (string, error) {
	return "/lib/svc/manifest/" + s.Prefix + "/" + s.Config.Name + ".xml", nil
}

func (s *solarisService) getFMRI() string {
	return "svc:/" + s.Prefix + "/" + s.Config.Name + ":default"
}

func (s *solarisService) Install() error {
	if err := s.Config.beginInstall(); err != nil {
		return err
	}
	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		return err
	}
	_, err = os.Stat(confPath)
	existed := err == nil
	if existed && !s.forceInstall() {
		return fmt.Errorf("%w: %s", ErrAlreadyInstalled, confPath)
	}

	path, err := s.execPath()
	if err != nil {
		return err
	}
	methodPath := s.methodScriptPath()
	if err := os.MkdirAll(filepath.Dir(methodPath), 0o755); err != nil {
		return err
	}
	Display := ""
	escaped := &bytes.Buffer{}
	if err := xml.EscapeText(escaped, []byte(s.DisplayName)); err == nil {
		Display = escaped.String()
	}

	methodFile, _, err := openInstallFile(methodPath, 0o755, true)
	if err != nil {
		return err
	}

	methodData := &struct {
		*Config
		Path       string
		Command    string
		MethodPath string
	}{
		Config:     s.Config,
		Path:       path,
		Command:    solarisShellCommand(path, s.Config.Arguments),
		MethodPath: methodPath,
	}

	if err := s.methodTemplate().Execute(methodFile, methodData); err != nil {
		_ = methodFile.Close()
		return err
	}
	if err := methodFile.Close(); err != nil {
		return err
	}
	if err := os.Chmod(methodPath, 0o755); err != nil {
		return err
	}

	f, _, err := openInstallFile(confPath, 0o644, true)
	if err != nil {
		return err
	}
	defer f.Close()

	to := &struct {
		*Config
		Prefix              string
		Display             string
		Path                string
		MethodPath          string
		StartTimeoutSeconds int
		StopTimeoutSeconds  int
	}{
		Config:              s.Config,
		Prefix:              s.Prefix,
		Display:             Display,
		Path:                path,
		MethodPath:          methodPath,
		StartTimeoutSeconds: solarisTimeoutSeconds(s.Config.Timeout.Start, 60),
		StopTimeoutSeconds:  solarisTimeoutSeconds(s.Config.Timeout.Stop, 60),
	}

	err = s.template().Execute(f, to)
	if err != nil {
		return err
	}

	// import service
	err = run("svcadm", "restart", "manifest-import")
	if err != nil {
		_ = rollbackNewInstallFile(confPath, existed)
		return err
	}

	return nil
}

func (s *solarisService) Uninstall() error {
	if err := s.Config.beginUninstall(); err != nil {
		return err
	}
	s.Stop()

	confPath, err := s.configPath()
	if err != nil {
		return err
	}
	err = os.Remove(confPath)
	if err != nil {
		return err
	}

	methodPath := s.methodScriptPath()
	if err := os.Remove(methodPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	// unregister service
	err = run("svcadm", "restart", "manifest-import")
	if err != nil {
		return err
	}

	return nil
}

func (s *solarisService) Status() (Status, error) {
	fmri := s.getFMRI()
	exitCode, out, err := runWithOutput("svcs", fmri)
	if exitCode != 0 {
		return StatusUnknown, ErrNotInstalled
	}

	re := regexp.MustCompile(`(degraded|disabled|legacy_run|maintenance|offline|online)\s+\w+` + fmri)
	matches := re.FindStringSubmatch(out)
	if len(matches) == 2 {
		status := string(matches[1])
		if status == "online" {
			return StatusRunning, nil
		} else {
			return StatusStopped, nil
		}
	}
	return StatusUnknown, err
}

func (s *solarisService) Start() error {
	return run("/usr/sbin/svcadm", "enable", "-s", s.getFMRI())
}

func (s *solarisService) Stop() error {
	return run("/usr/sbin/svcadm", "disable", "-s", s.getFMRI())
}

func (s *solarisService) Restart() error {
	return run("/usr/sbin/svcadm", "restart", "-s", s.getFMRI())
}

func (s *solarisService) Run() error {
	return runService(s.i, s, s.Option)
}

func (s *solarisService) Logger(errs chan<- error) (Logger, error) {
	if interactive {
		return ConsoleLogger, nil
	}
	return s.SystemLogger(errs)
}

func (s *solarisService) SystemLogger(errs chan<- error) (Logger, error) {
	return newSysLogger(s.Name, errs)
}

func solarisTimeoutSeconds(d time.Duration, fallback int) int {
	if d <= 0 {
		return fallback
	}

	seconds := int(d.Seconds())
	if seconds < 1 {
		return 1
	}

	return seconds
}

var manifest = `<?xml version="1.0"?>
<!DOCTYPE service_bundle SYSTEM "/usr/share/lib/xml/dtd/service_bundle.dtd.1">

<service_bundle type='manifest' name='golang-{{.Name}}'>
<service
	name='{{.Prefix}}/{{.Name}}'
	type='service'
	version='1'>
	
	<create_default_instance enabled='false' />

	<single_instance />

	<!--
	  Wait for network interfaces to be initialized.
	-->
	<dependency name='network'
	    grouping='require_all'
	    restart_on='restart'
	    type='service'>
	    <service_fmri value='svc:/milestone/network:default'/>
	</dependency>

	<!--
	  Wait for all local filesystems to be mounted.
	-->
	<dependency name='filesystem-local'
	    grouping='require_all'
	    restart_on='none'
	    type='service'>
	    <service_fmri
		value='svc:/system/filesystem/local:default'/>
	</dependency>

	<exec_method
		type='method'
		name='start'
		exec='{{.MethodPath}} start'
		timeout_seconds='{{.StartTimeoutSeconds}}'>
		{{- if .UserName}}
		<method_context>
			<method_credential user='{{.UserName}}' />
		</method_context>
		{{- end}}
	</exec_method>

	<exec_method
		type='method'
		name='stop'
		exec=':kill'
		timeout_seconds='{{.StopTimeoutSeconds}}' />

	<property_group name='startd' type='framework'>
		<propval name='duration' type='astring' value='contract' />
	</property_group>
	
	<stability value='Unstable' />

	<template>
                <common_name>
                        <loctext xml:lang='C'>
                                {{.Display}}
                        </loctext>
                </common_name>
        </template>
</service>

</service_bundle>
`

const solarisMethodScript = `#!/sbin/sh
. /lib/svc/share/smf_include.sh

case "$1" in
start)
{{- range $k, $v := .EnvVars}}
	export {{$k}}={{$v|shquote}}
{{- end}}
{{- if .WorkingDirectory}}
	cd {{.WorkingDirectory|shquote}} || exit $SMF_EXIT_ERR_CONFIG
{{- end}}
{{- if .ChRoot}}
	exec /usr/sbin/chroot {{.ChRoot|shquote}} /sbin/sh -c {{.Command|shquote}}
{{- else}}
	{{.Command}}
{{- end}}
	;;
stop)
	exit $SMF_EXIT_OK
	;;
*)
	echo "Usage: $0 {start|stop}" >&2
	exit $SMF_EXIT_ERR_CONFIG
	;;
esac
`
