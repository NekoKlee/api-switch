package main

import (
	"github.com/NekoKlee/api-switch/internal/probe"
	"github.com/NekoKlee/api-switch/internal/protocol"
	"github.com/NekoKlee/api-switch/internal/service"
)

func (a *App) ExportManifest() (string, error) {
	v, e := a.core.ExportManifest()
	return v, a.core.PublicError(e)
}
func (a *App) ImportManifest(raw, revision string) error {
	return a.core.PublicError(a.core.ImportManifest(raw, revision))
}
func (a *App) PreviewSelection(q service.Selection) (service.Preview, error) {
	v, e := a.core.PreviewSelection(a.ctx, q)
	return v, a.core.PublicError(e)
}
func (a *App) ApplySelection(q service.Selection, expected []string) (service.Result, error) {
	v, e := a.core.ApplySelection(a.ctx, q, expected)
	return v, a.core.PublicError(e)
}
func (a *App) HistoryDiff(c protocol.ClientID, id string) ([]string, error) {
	v, e := a.core.Diff(c, id)
	return v, a.core.PublicError(e)
}
func (a *App) RestoreSnapshot(c protocol.ClientID, id string, expected []string) error {
	_, e := a.core.Rollback(a.ctx, c, id, expected)
	return a.core.PublicError(e)
}
func (a *App) Diagnostics(c protocol.ClientID, expected []string) (probe.Report, error) {
	v, e := a.core.Diagnostics(a.ctx, c, expected)
	return v, a.core.PublicError(e)
}
