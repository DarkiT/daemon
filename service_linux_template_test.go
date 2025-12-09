package service

import "testing"

func TestGetTemplateFunctions(t *testing.T) {
	fns := getTemplateFunctions()
	cmd := fns["cmd"].(func(string) string)
	cmdEscape := fns["cmdEscape"].(func(string) string)

	if cmd(`a"b`) != `"a\"b"` {
		t.Fatalf("cmd escape failed")
	}
	if cmdEscape("a b") != "a\\x20b" {
		t.Fatalf("cmdEscape failed")
	}
}
