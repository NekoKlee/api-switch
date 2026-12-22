//go:build playwright

package main

import (
	"github.com/NekoKlee/api-switch/internal/env"
	"github.com/NekoKlee/api-switch/internal/service"
	"encoding/json"
	"os"
	"reflect"
	"sync"
	"testing"
)

// Test-only stdio transport for Playwright. No listener, disk fixture IPC or
// test hooks in the distributed app. Require the full isolation contract.
func TestPlaywrightBridge(t *testing.T) {
	if os.Getenv("API_SWITCH_TEST_PIPE") != "stdio" {
		t.Skip("started by Playwright")
	}
	p, err := env.Resolve()
	if err != nil || p.Sandbox == "" {
		t.Fatal("sandbox required")
	}
	a := &App{core: service.New(p)}
	a.startup(t.Context())
	type request struct {
		ID     int
		Method string
		Args   []json.RawMessage
	}
	type response struct {
		ID    int
		Data  any
		Error string
	}
	input, output := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	var wg sync.WaitGroup
	var mu sync.Mutex
	defer wg.Wait()
	for {
		var req request
		if input.Decode(&req) != nil {
			return
		}
		wg.Go(func() {
			res := response{ID: req.ID}
			defer func() { mu.Lock(); defer mu.Unlock(); _ = output.Encode(res) }()
			if req.Method == "Window" || req.Method == "ReportNoDrag" {
				res.Data = false
				return
			}
			f := reflect.ValueOf(a).MethodByName(req.Method)
			if !f.IsValid() || f.Type().NumIn() != len(req.Args) {
				res.Error = "ERR_METHOD"
				return
			}
			var args []reflect.Value
			for i, data := range req.Args {
				arg := reflect.New(f.Type().In(i))
				if json.Unmarshal(data, arg.Interface()) != nil {
					res.Error = "ERR_ARGUMENT"
					return
				}
				args = append(args, arg.Elem())
			}
			for _, out := range f.Call(args) {
				if e, ok := out.Interface().(error); ok {
					res.Error = e.Error()
				} else if out.Interface() != nil {
					res.Data = out.Interface()
				}
			}
		})
	}
}
