package services

import (
	"context"

	"github.com/xusenlin/berth/core/schedule"
)

func (s *Servers) Tasks(ctx context.Context, id string) ([]schedule.TaskStatus, error) {
	c, env, err := s.B.client(ctx, id)
	if err != nil {
		return nil, err
	}
	return (schedule.Manager{C: c, Env: env}).List(ctx)
}

func (s *Servers) SaveTask(ctx context.Context, id string, task schedule.Task) error {
	c, env, err := s.B.client(ctx, id)
	if err != nil {
		return err
	}
	return (schedule.Manager{C: c, Env: env}).Save(ctx, task)
}

func (s *Servers) DeleteTask(ctx context.Context, id, taskID string) error {
	c, env, err := s.B.client(ctx, id)
	if err != nil {
		return err
	}
	return (schedule.Manager{C: c, Env: env}).Delete(ctx, taskID)
}
