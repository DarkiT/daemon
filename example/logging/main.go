// Copyright 2015 Daniel Theophanes.
// Use of this source code is governed by a zlib-style
// license that can be found in the LICENSE file.

// Simple service that only works by printing a log message every few seconds.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	service "github.com/darkit/daemon" //nolint:depguard
)

var (
	logger            service.Logger    //nolint:gochecknoglobals
	logTickerDuration = 2 * time.Second //nolint:gochecknoglobals
	loggerMu          sync.RWMutex      //nolint:gochecknoglobals
)

func setLogger(l service.Logger) {
	loggerMu.Lock()
	logger = l
	loggerMu.Unlock()
}

func getLogger() service.Logger {
	loggerMu.RLock()
	defer loggerMu.RUnlock()
	return logger
}

// Program structures.
//
//	Define Start and Stop methods.
type program struct {
	exit chan struct{}
}

//nolint:errcheck
func (p *program) Start(_ service.Service) error {
	l := getLogger()
	if service.Interactive() {
		l.Info("Running in terminal.")
	} else {
		l.Info("Running under service manager.")
	}
	p.exit = make(chan struct{})

	// Start should not block. Do the actual work async.
	go p.run()
	return nil
}

//nolint:errcheck,unparam
func (p *program) run() error {
	l := getLogger()
	l.Infof("I'm running %v.", service.Platform())
	ticker := time.NewTicker(logTickerDuration)
	for {
		select {
		case tm := <-ticker.C:
			l.Infof("Still running at %v...", tm)
		case <-p.exit:
			ticker.Stop()
			return nil
		}
	}
}

//nolint:errcheck
func (p *program) Stop(_ service.Service) error {
	// Any work in Stop should be quick, usually a few seconds at most.
	getLogger().Info("I'm Stopping!")
	close(p.exit)
	return nil
}

// Service setup.
//
//	Define service config.
//	Create the service.
//	Setup the logger.
//	Handle service controls (optional).
//	Run the service.
func main() {
	svcFlag := flag.String("service", "", "Control the system service.")
	emitConfigDir := flag.String("emit-config", "", "将日志配置模板写入目录后退出。")
	flag.Parse()

	options := make(service.KeyValue)
	options["Restart"] = "on-success"
	options["SuccessExitStatus"] = "1 2 8 SIGKILL"
	svcConfig := &service.Config{
		Name:        "GoServiceExampleLogging",
		DisplayName: "Go Service Example for Logging",
		Description: "This is an example Go service that outputs log messages.",
		Dependencies: []string{
			"Requires=network.target",
			"After=network-online.target syslog.target",
		},
		Option: options,
	}

	prg := &program{}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatal(err)
	}
	errs := make(chan error, 5)
	l, err := s.Logger(errs)
	if err != nil {
		log.Fatal(err)
	}
	setLogger(l)

	go func() {
		for {
			err := <-errs
			if err != nil {
				log.Print(err)
			}
		}
	}()

	if len(*svcFlag) != 0 {
		err := service.Control(s, *svcFlag)
		if err != nil {
			log.Printf("Valid actions: %q\n", []string{
				service.ControlActionStart, service.ControlActionStop,
				service.ControlActionRestart, service.ControlActionInstall, service.ControlActionUninstall,
			})
			log.Fatal(err)
		}
		return
	}

	if *emitConfigDir != "" {
		if err := os.MkdirAll(*emitConfigDir, 0o755); err != nil {
			log.Fatal(err)
		}

		files := map[string]string{
			"logrotate.conf":       service.GenerateLogrotateConfig(svcConfig.Name, "/var/log/go-service-example.log"),
			"journald.conf":        service.GenerateSystemdJournalConfig(svcConfig.Name),
			"windows-eventlog.ps1": service.GenerateWindowsEventLogConfig("Application", svcConfig.DisplayName),
		}

		for name, content := range files {
			path := filepath.Join(*emitConfigDir, name)
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				log.Fatal(err)
			}
			fmt.Printf("写入 %s\n", path)
		}
		return
	}
	err = s.Run()
	if err != nil {
		_ = getLogger().Error(err)
	}
}
