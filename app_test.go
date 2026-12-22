package main

import (
	"github.com/NekoKlee/api-switch/internal/fsx"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/service"
	"github.com/NekoKlee/api-switch/internal/testkit"
	"os"
	"testing"
)

func TestCheckBindingIncludesPermissions(t *testing.T) {
	p := testkit.Sandbox(t)
	app := App{core: service.New(p)}
	app.startup(t.Context())
	if app.Check("claude").Status != probe.Missing {
		t.Fatal("missing file")
	}
	testkit.Must(t, os.MkdirAll(os.Getenv("CLAUDE_HOME"), 0700))
	testkit.Must(t, os.WriteFile(p.Claude, []byte("{}"), 0600))
	if r := app.Check("claude"); r.Status != probe.Passed || r.Private {
		t.Fatal("inherited DACL hidden", r)
	}
	testkit.Must(t, fsx.Write(p.Claude, []byte("{}")))
	if r := app.Check("claude"); r.Status != probe.Passed || !r.Private {
		t.Fatal("protected DACL not reflected", r)
	}
}
