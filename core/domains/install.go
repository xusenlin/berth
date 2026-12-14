package domains

import (
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/xusenlin/berth/core/app"
	"github.com/xusenlin/berth/core/deploy"
	"github.com/xusenlin/berth/core/server"
)

const Version = "2.11.9"
const ReloadCommand = "caddy reload --config {{shared}}/Caddyfile --adapter caddyfile --address " + socket
const args = "run --config {{shared}}/Caddyfile --adapter caddyfile"

// Custom builds from scripts/build-caddy.sh include both upstream licenses.
//
//go:embed bundle/*.tar.gz
var bundle embed.FS

func archive(arch string) (file, checksum string) {
	switch arch {
	case "x86_64", "amd64":
		return "caddy_" + Version + "_ratelimit_linux_amd64.tar.gz", "d819f19e06440563ca360dc2a26ffbfef64d5e43a47c57473ec6b813ce005918"
	case "aarch64", "arm64":
		return "caddy_" + Version + "_ratelimit_linux_arm64.tar.gz", "89a70e5c396518355878d71fa5e8569adf4debb799ce04e6ce4429698690b1e2"
	}
	return "", ""
}

func spec(env server.Env) app.App {
	shared := app.PathsOf(env, name).Shared
	return app.App{
		Name: name, Entry: name, Preset: name, Args: args, Port: 443, ReloadCommand: ReloadCommand,
		Autostart: true, Restart: app.RestartOnFailure, Backup: true,
		Health: app.Health{Type: app.HealthProcess, Timeout: 4},
		Env:    map[string]string{"XDG_DATA_HOME": shared + "/data", "XDG_CONFIG_HOME": shared + "/config"},
	}
}

func supported(env server.Env) error {
	if env.Mode != server.ModeRoot || !env.Systemd {
		return errors.New("内置 Caddy 需要使用 root 连接运行 systemd 的服务器，以监听 80 和 443 端口")
	}
	if file, _ := archive(env.Arch); file == "" {
		return fmt.Errorf("没有适用于 %s 的内置 Caddy，仅支持 Linux amd64 和 arm64", env.Arch)
	}
	return nil
}

// managed distinguishes our app from an unrelated app with the same name.
func managed(info app.Info) error {
	a := info.App
	if info.Error != "" || a.Preset != name || a.Entry != name || a.Args != args || a.Port != 443 {
		return errors.New("已存在同名应用或 Caddy 启动设置已更改，无法接管。请检查 caddy 应用设置")
	}
	return nil
}

// Install also resumes an interrupted first upload. Publishing over a
// working release requires the caller to identify that exact release.
func Install(ctx context.Context, d *deploy.Deployer, expected string, report func(deploy.Event)) (deploy.Result, error) {
	m := d.M
	if err := supported(m.Env); err != nil {
		return deploy.Result{}, err
	}
	file, sum := archive(m.Env.Arch)
	data, err := bundle.ReadFile("bundle/" + file)
	if err != nil {
		return deploy.Result{}, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != sum {
		return deploy.Result{}, errors.New("内置 Caddy 校验失败")
	}
	dir, err := os.MkdirTemp("", "berth-caddy-*")
	if err != nil {
		return deploy.Result{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return deploy.Result{}, err
	}

	apps, err := m.List(ctx)
	if err != nil {
		return deploy.Result{}, err
	}
	info, found := find(apps)
	if found {
		if err := managed(info); err != nil {
			return deploy.Result{}, err
		}
	}
	if expected != info.Current {
		return deploy.Result{}, errors.New("Caddy 版本已变化，请刷新后重试")
	}
	if expected == "" {
		used, err := m.UsedPorts(ctx, name)
		if err != nil {
			return deploy.Result{}, err
		}
		for _, port := range []int{80, 443} {
			if used[port] {
				return deploy.Result{}, fmt.Errorf("端口 %d 已被占用，请先释放该端口", port)
			}
		}
		if !found {
			if _, err := m.Create(ctx, spec(m.Env)); err != nil {
				return deploy.Result{}, err
			}
		}
	}
	f, err := m.ReadShared(ctx, name, config)
	if err != nil {
		return deploy.Result{}, err
	}
	if !f.Exists && expected == "" {
		if _, err := m.WriteShared(ctx, name, config, header, 0); err != nil {
			return deploy.Result{}, err
		}
	} else if _, err := parse(f.Content); err != nil {
		return deploy.Result{}, err
	}
	return d.Deploy(ctx, name, path, report)
}
