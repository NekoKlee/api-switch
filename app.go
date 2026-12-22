package main

import (
	"github.com/NekoKlee/api-switch/internal/adapters"
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/security"
	"github.com/NekoKlee/api-switch/internal/service"
	"github.com/NekoKlee/api-switch/internal/store"
	"github.com/NekoKlee/api-switch/internal/tx"
	"github.com/NekoKlee/api-switch/internal/winframe"
	"context"
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"log"
	"strings"
	"sync"
)

type App struct {
	core    *service.Service
	ctx     context.Context
	mu      sync.Mutex
	fetches map[string]context.CancelFunc
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	_, _ = a.core.Startup()
}
func (a *App) desktop(ctx context.Context) {
	a.startup(ctx)
	err := winframe.Install(func(maximized bool) {
		runtime.EventsEmit(ctx, "window:state-changed", map[string]bool{"maximized": maximized})
	})
	if err != nil {
		log.Print("Native frame unavailable")
	}
}
func (a *App) Bootstrap() (service.Desktop, error) { return a.core.Bootstrap() }
func (a *App) SaveDraft(d service.Draft) error     { return a.core.PublicError(a.core.SaveDraft(d)) }
func (a *App) ReadDraft() service.Draft            { return a.core.ReadDraft() }
func (a *App) Pending() (tx.Pending, error) {
	p, err := a.core.Startup()
	if err != nil {
		return tx.Pending{}, errors.New("ERR_STARTUP_RECOVERY")
	}
	return p, nil
}
func (a *App) Recover(id string, keep bool) error {
	if err := a.core.Recover(id, keep); err != nil {
		return errors.New("ERR_RECOVERY_FAILED")
	}
	return nil
}
func (a *App) Check(client string) probe.Layer { return a.core.Local(a.ctx, protocol.ClientID(client)) }
func (a *App) SaveSettings(p service.Settings) error {
	return a.core.PublicError(a.core.SaveSettings(p))
}
func (a *App) Profiles() (store.Catalog, error) {
	list, err := a.core.Profiles()
	return list, a.core.PublicError(err)
}
func (a *App) SaveProfile(p store.Profile, patches map[protocol.ClientID]security.SecretPatch, revision string) error {
	for c, patch := range patches {
		if err := service.CheckDraft(adapters.Change{ID: p.ID, Name: p.Name, Binding: p.Bindings[c], Secret: patch}); err != nil {
			return a.core.PublicError(err)
		}
	}
	return a.core.PublicError(a.core.SaveProfile(p, patches, revision))
}
func (a *App) DeleteProfile(id, revision string) error {
	return a.core.PublicError(a.core.DeleteProfile(id, revision))
}

type ModelList struct {
	Layer probe.Layer `json:"layer"`
	IDs   []string    `json:"ids"`
}

func (a *App) FetchModels(id string, b protocol.ClientCapability, key string) (ModelList, error) {
	if id == "" || len(key) >= 6 && strings.Contains(b.CanonicalBaseURL, key) {
		return ModelList{}, protocol.ErrURL
	}
	a.mu.Lock()
	if a.fetches == nil {
		a.fetches = map[string]context.CancelFunc{}
	}
	if a.fetches[id] != nil {
		a.mu.Unlock()
		return ModelList{}, errors.New("ERR_BUSY")
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.fetches[id] = cancel
	a.mu.Unlock()
	defer func() { cancel(); a.mu.Lock(); delete(a.fetches, id); a.mu.Unlock() }()
	l, ids, err := a.core.FetchModels(ctx, b, key)
	if ctx.Err() != nil {
		return ModelList{}, errors.New("ERR_CANCELLED")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = nil
		l.Status = probe.Unavailable
	}
	return ModelList{l, ids}, a.core.PublicError(err)
}
func (a *App) CancelFetch(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if cancel := a.fetches[id]; cancel != nil {
		cancel()
	}
}
func (a *App) CheckEndpoint(b protocol.ClientCapability, key string) (probe.Layer, error) {
	l, err := a.core.CheckEndpoint(a.ctx, b, key)
	return l, a.core.PublicError(err)
}
func (a *App) PreviewApply(p adapters.Change) (service.Preview, error) {
	if err := service.CheckDraft(p); err != nil {
		return service.Preview{}, a.core.PublicError(err)
	}
	v, err := a.core.Preview(a.ctx, p)
	return v, a.core.PublicError(err)
}
func (a *App) ApplySimple(inputs []service.Input, revision string, manual bool) (service.Outcome, error) {
	out, err := a.core.ApplySimple(a.ctx, inputs, revision, manual)
	return out, a.core.PublicError(err)
}
func (a *App) SwitchProfile(id string, c protocol.ClientID, revision string, expected []string) (service.Result, error) {
	r, err := a.core.Switch(a.ctx, id, c, revision, expected)
	return r, a.core.PublicError(err)
}
func (a *App) EditClient(c protocol.ClientID, expected []string, model string, patch security.SecretPatch) (service.Result, error) {
	r, err := a.core.EditCurrent(a.ctx, c, expected, model, patch)
	return r, a.core.PublicError(err)
}
func (a *App) TestClient(c protocol.ClientID, expected []string) (probe.Report, error) {
	r, err := a.core.TestCurrent(a.ctx, c, expected)
	return r, a.core.PublicError(err)
}
func (a *App) Restore(c protocol.ClientID, id string, expected []string, action string) error {
	return a.core.PublicError(a.core.RestoreLatest(a.ctx, c, id, expected, action))
}
func (a *App) ReportNoDrag(rects []winframe.Rect) { winframe.Report(rects) }
func (a *App) Window(action string) bool {
	switch action {
	case "minimize":
		runtime.WindowMinimise(a.ctx)
	case "toggle":
		runtime.WindowToggleMaximise(a.ctx)
	case "close":
		runtime.Quit(a.ctx)
		return false
	}
	return runtime.WindowIsMaximised(a.ctx)
}
