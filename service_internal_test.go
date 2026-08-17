package service

import (
	"errors"
	"testing"
	"time"
)

type fakeSystem struct {
	name        string
	detect      bool
	interactive bool
}

func (f fakeSystem) String() string                              { return f.name }
func (f fakeSystem) Detect() bool                                { return f.detect }
func (f fakeSystem) Interactive() bool                           { return f.interactive }
func (f fakeSystem) New(_ Interface, _ *Config) (Service, error) { return nil, nil }

func TestKeyValueAccessors(t *testing.T) {
	kv := KeyValue{
		"b":   true,
		"i":   2,
		"s":   "text",
		"f":   1.5,
		"fn":  func() {},
		"bad": "not-bool",
	}

	if !kv.bool("b", false) || kv.bool("bad", true) != true {
		t.Fatalf("bool accessor failed")
	}
	if kv.int("i", 0) != 2 || kv.int("missing", 3) != 3 {
		t.Fatalf("int accessor failed")
	}
	if kv.string("s", "") != "text" || kv.string("missing", "d") != "d" {
		t.Fatalf("string accessor failed")
	}

	kv["i64"] = int64(8)
	kv["fint"] = float64(4)
	kv["fpartial"] = 1.5
	kv["dur"] = 3 * time.Second
	if kv.int("i64", 0) != 8 || kv.int("fint", 0) != 4 || kv.int("fpartial", 9) != 9 {
		t.Fatalf("int coercion failed")
	}
	if kv.string("i64", "") != "8" || kv.string("dur", "") != "3" {
		t.Fatalf("string coercion failed")
	}
	if kv.float64("f", 0) != 1.5 || kv.float64("missing", 2) != 2 {
		t.Fatalf("float accessor failed")
	}
	if kv.funcSingle("fn", nil) == nil || kv.funcSingle("none", func() {}) == nil {
		t.Fatalf("func accessor failed")
	}
}

func TestNewValidation(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
	})

	if _, err := New(&stubInterface{}, &Config{}); !errors.Is(err, ErrNameFieldRequired) {
		t.Fatalf("expected ErrNameFieldRequired, got %v", err)
	}

	ChooseSystem() // clears registry
	if _, err := New(&stubInterface{}, &Config{Name: "n"}); !errors.Is(err, ErrNoServiceSystemDetected) {
		t.Fatalf("expected ErrNoServiceSystemDetected, got %v", err)
	}
}

func TestChooseSystemAndPlatform(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
	})

	sys := fakeSystem{name: "fake", detect: true, interactive: false}
	ChooseSystem(sys)

	if Platform() != "fake" {
		t.Fatalf("unexpected platform %s", Platform())
	}
	if Interactive() {
		t.Fatalf("interactive should be false")
	}
	if ChosenSystem().String() != "fake" {
		t.Fatalf("chosen system mismatch")
	}
	if len(AvailableSystems()) != 1 {
		t.Fatalf("available systems length mismatch")
	}
}

type controlStub struct {
	calls []string
	err   error
}

func (c *controlStub) Run() error { return nil }
func (c *controlStub) Start() error {
	c.calls = append(c.calls, "start")
	return c.err
}

func (c *controlStub) Stop() error {
	c.calls = append(c.calls, "stop")
	return c.err
}

func (c *controlStub) Restart() error {
	c.calls = append(c.calls, "restart")
	return c.err
}

func (c *controlStub) Install() error {
	c.calls = append(c.calls, "install")
	return c.err
}

func (c *controlStub) Uninstall() error {
	c.calls = append(c.calls, "uninstall")
	return c.err
}
func (c *controlStub) Logger(chan<- error) (Logger, error)       { return nil, nil }
func (c *controlStub) SystemLogger(chan<- error) (Logger, error) { return nil, nil }
func (c *controlStub) String() string                            { return "stub" }
func (c *controlStub) Platform() string                          { return "stub" }
func (c *controlStub) Status() (Status, error)                   { return StatusUnknown, nil }

func TestControl(t *testing.T) {
	stub := &controlStub{}
	actions := []string{
		ControlActionStart,
		ControlActionStop,
		ControlActionRestart,
		ControlActionInstall,
		ControlActionUninstall,
	}
	for _, act := range actions {
		if err := Control(stub, act); err != nil {
			t.Fatalf("control %s failed: %v", act, err)
		}
	}
	if len(stub.calls) != len(actions) {
		t.Fatalf("expected %d calls, got %d", len(actions), len(stub.calls))
	}

	stub.err = errors.New("boom")
	if err := Control(stub, ControlActionStart); err == nil {
		t.Fatalf("expected error on failure")
	}
	if err := Control(stub, "unknown"); err == nil {
		t.Fatalf("expected error on unknown action")
	}
}

func TestChooseSystemCopiesInputSlice(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
	})

	systems := []System{fakeSystem{name: "original", detect: true}}
	ChooseSystem(systems...)
	systems[0] = fakeSystem{name: "mutated", detect: true}

	if got := AvailableSystems()[0].String(); got != "original" {
		t.Fatalf("expected copied registry, got %q", got)
	}
}

func TestAvailableSystemsReturnsCopy(t *testing.T) {
	savedSystem, savedRegistry := system, systemRegistry
	t.Cleanup(func() {
		system, systemRegistry = savedSystem, savedRegistry
	})

	ChooseSystem(fakeSystem{name: "one", detect: true})
	got := AvailableSystems()
	got[0] = fakeSystem{name: "changed", detect: true}

	if AvailableSystems()[0].String() != "one" {
		t.Fatalf("expected AvailableSystems to return a copy")
	}
}
