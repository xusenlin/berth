package services

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/egoist/mygo"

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

// BackupDirectory previews where a saved backup task will write its archives.
func (s *Servers) BackupDirectory(home, name, taskID string) string {
	return schedule.BackupDirectory(home, name, taskID)
}

// DownloadLatestBackup asks for a local destination and downloads the latest
// completed artifact of this task. An empty result means the user cancelled.
func (s *Servers) DownloadLatestBackup(ctx context.Context, id, taskID string, progress *mygo.Channel[schedule.DownloadProgress]) (string, error) {
	c, env, err := s.B.client(ctx, id)
	if err != nil {
		return "", err
	}
	m := schedule.Manager{C: c, Env: env}
	a, err := m.Latest(ctx, taskID)
	if err != nil {
		return "", err
	}
	if a == nil {
		return "", errors.New("该任务还没有可下载的备份")
	}
	var dest string
	if DebugPick != nil {
		dest = DebugPick()
	} else {
		dir, _ := mygo.App.Path(mygo.PathDownloads)
		dest, err = mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent: mygo.CallerWindow(ctx), Title: "下载最近备份",
			DefaultPath: filepath.Join(dir, safeFileName(a.Name)),
		})
	}
	if err != nil || dest == "" {
		return "", err
	}
	if err = m.DownloadWithProgress(ctx, a, dest, func(p schedule.DownloadProgress) { _ = progress.Send(p) }); err != nil {
		return "", err
	}
	return dest, nil
}
