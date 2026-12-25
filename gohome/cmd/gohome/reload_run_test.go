//go:build darwin || linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTUI_ConfigReloadsClassifier(t *testing.T) {
	t.Parallel()
	w := newPTYWorld(t)
	settings := func(classifier string) string {
		return fmt.Sprintf(`{"defaultModel": "main", "retry": {"maxRetries": 0}, "autoMode": {"model": "fast"}, "modelConfig": {
		  "main": {"wire": "openai", "baseURL": %[1]q, "modelName": "m", "contextWindow": 100000},
		  "fast": {"wire": "openai", "baseURL": %[1]q, "modelName": %[2]q, "contextWindow": 100000}}}`, w.model.url, classifier)
	}
	writeGlobalSettings(t, w.userHome, settings("old-classifier"))
	dir := t.TempDir()
	next, editor := filepath.Join(dir, "next.json"), filepath.Join(dir, "editor")
	for path, text := range map[string]string{next: settings("new-classifier"), editor: "#!/bin/sh\ncat '" + next + "' > \"$1\"\n"} {
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w.env = []string{"VISUAL=" + editor}

	p := w.start(t, "--auto")
	p.send(t, "/config")
	p.waitText(t, "Global")
	p.tty.write(t, "\x05")
	p.waitText(t, "Settings saved and applied.")
	shown := len(p.tty.raw())
	p.tty.write(t, "\x1b")
	p.waitUntil(t, "the closed editor", func() bool { return len(p.tty.raw()) > shown })
	time.Sleep(200 * time.Millisecond)
	p.send(t, "please-go")
	w.model.answer(t, w.shellCall())
	p.waitRequests(t, 2)
	if req := w.model.requests()[1]; !strings.Contains(req, `"model":"new-classifier"`) {
		t.Errorf("classifier request = %s, want the new model name", req)
	}
}
