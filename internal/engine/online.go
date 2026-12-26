package engine

import (
	"errors"
	"time"

	"github.com/BillBlueInnit/boxpilot-cli/internal/model"
)

func (a App) SetMode(p model.Profile, m string) error {
	old := p.Mode
	p.Mode = m
	if e := p.Validate(); e != nil {
		return e
	}
	i, e := a.Instance()
	if e != nil {
		return e
	}
	if i.Alive() {
		if e = i.API.Mode(a.Ctx, m); e != nil {
			return e
		}
	}
	if e = a.Save(p); e != nil && i.Alive() {
		return errors.Join(e, i.API.Mode(a.Ctx, old))
	}
	return e
}

func (a App) Select(p model.Profile, group, id string) error {
	i, e := a.Live()
	if e != nil {
		return e
	}
	if e = i.API.Select(a.Ctx, group, id); e != nil {
		return e
	}
	if p.Selected == nil {
		p.Selected = map[string]string{}
	}
	p.Selected[group] = id
	return a.Save(p)
}

func (a App) Access(p model.Profile, mode, lan string, ttl time.Duration) error {
	p.Access = mode
	p.LANIf = lan
	if e := p.Validate(); e != nil {
		return e
	}
	if e := a.Start(p, true, ttl); e != nil {
		return e
	}
	return a.Save(p)
}
