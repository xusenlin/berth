package services

import (
	"context"

	"github.com/egoist/mygo"
	"github.com/xusenlin/berth/core/deploy"
	"github.com/xusenlin/berth/core/domains"
)

func (s *Servers) Domains(ctx context.Context, id string) (domains.DomainState, error) {
	m, err := s.B.manager(ctx, id)
	if err != nil {
		return domains.DomainState{}, err
	}
	return domains.State(ctx, m)
}

func (s *Servers) InstallCaddy(ctx context.Context, id, release string, progress *mygo.Channel[deploy.Event]) (deploy.Result, error) {
	m, err := s.B.manager(ctx, id)
	if err != nil {
		return deploy.Result{}, err
	}
	d := &deploy.Deployer{ServerID: id, M: m}
	return outcome(domains.Install(ctx, d, release, func(e deploy.Event) { _ = progress.Send(e) }))
}

func (s *Servers) ChangeDomain(ctx context.Context, id, revision, previous string, replacement *domains.Binding) error {
	m, err := s.B.manager(ctx, id)
	if err != nil {
		return err
	}
	return domains.Change(ctx, id, m, revision, previous, replacement)
}
