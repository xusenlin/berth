package domains

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/xusenlin/berth/core/app"
	"github.com/xusenlin/berth/core/deploy"
	"github.com/xusenlin/berth/core/server"
	"github.com/xusenlin/berth/core/ssh"
)

type DomainState struct {
	Bundled      string                 `json:"bundled"`
	Problem      string                 `json:"problem"`
	Release      string                 `json:"release"`
	Running      bool                   `json:"running"`
	Revision     string                 `json:"revision"`
	Bindings     []Binding              `json:"bindings"`
	Certificates map[string]Certificate `json:"certificates"`
}

type Certificate struct {
	Invalid bool   `json:"invalid"`
	Expires string `json:"expires"`
	Error   string `json:"error"`
}

func find(apps []app.Info) (app.Info, bool) {
	for _, a := range apps {
		if a.App.Name == name {
			return a, true
		}
	}
	return app.Info{}, false
}

func State(ctx context.Context, m *app.Manager) (DomainState, error) {
	s := DomainState{Bundled: Version, Bindings: []Binding{}, Certificates: map[string]Certificate{}}
	if err := supported(m.Env); err != nil {
		s.Problem = err.Error()
		return s, nil
	}
	apps, err := m.List(ctx)
	if err != nil {
		return s, err
	}
	info, found := find(apps)
	if !found {
		return s, nil
	}
	if err := managed(info); err != nil {
		s.Problem = err.Error()
		return s, nil
	}
	s.Release = info.Current
	s.Running = info.Status.Active == "active"
	if s.Release == "" {
		return s, nil
	}
	f, err := m.ReadShared(ctx, name, config)
	if err != nil {
		return s, err
	}
	bindings, err := parse(f.Content)
	if err != nil {
		s.Problem = err.Error()
		return s, nil
	}
	s.Revision = revision(f.Content)
	s.Bindings = bindings
	if s.Running && len(bindings) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		results := make([]Certificate, len(bindings))
		var group errgroup.Group
		group.SetLimit(5)
		for i, b := range bindings {
			group.Go(func() error {
				results[i] = probe(ctx, m.C, b.Host)
				return nil
			})
		}
		group.Wait()
		for i, b := range bindings {
			s.Certificates[b.Host] = results[i]
		}
	}
	return s, nil
}

// Verify what the server actually presents for this SNI, without relying
// on local DNS, making an HTTP request, or reading private keys.
func probe(ctx context.Context, c *ssh.Client, host string) Certificate {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := c.DialRemote(ctx, "127.0.0.1:443")
	if err != nil {
		return Certificate{Error: err.Error()}
	}
	defer conn.Close()
	client := tls.Client(conn, &tls.Config{ServerName: host})
	if err := client.HandshakeContext(ctx); err != nil {
		var invalid *tls.CertificateVerificationError
		return Certificate{Error: err.Error(), Invalid: errors.As(err, &invalid)}
	}
	return Certificate{Expires: client.ConnectionState().PeerCertificates[0].NotAfter.Format(time.DateOnly)}
}

func Change(ctx context.Context, id string, m *app.Manager, expected, previous string, replacement *Binding) error {
	if err := supported(m.Env); err != nil {
		return err
	}
	unlock, ok := deploy.LockApp(id, name)
	if !ok {
		return errors.New("Caddy 正在执行其他操作，请稍后重试")
	}
	defer unlock()
	apps, err := m.List(ctx)
	if err != nil {
		return err
	}
	info, ok := find(apps)
	if !ok || info.Current == "" || info.Status.Active != "active" {
		return errors.New("请先安装并启动 Caddy")
	}
	if err := managed(info); err != nil {
		return err
	}
	f, err := m.ReadShared(ctx, name, config)
	if err != nil {
		return err
	}
	hash := revision(f.Content)
	if hash != expected {
		return app.ErrModified
	}
	bindings, err := parse(f.Content)
	if err != nil {
		return err
	}
	updated, err := change(bindings, previous, replacement, apps)
	if err != nil {
		return err
	}
	content, err := patch(f.Content, previous, updated)
	if err != nil {
		return err
	}
	return apply(ctx, m, info, hash, content, true)
}

// ProtectTarget prevents a deleted or moved app from leaving a public
// proxy to a port which may be reassigned to an unrelated service.
func ProtectTarget(ctx context.Context, m *app.Manager, target string, newPort int) error {
	if m.Env.Mode != server.ModeRoot || target == name {
		return nil
	}
	sc, err := m.C.SFTP()
	if err != nil {
		return err
	}
	if _, err := sc.Lstat(app.PathsOf(m.Env, name).Shared + "/" + config); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	apps, err := m.List(ctx)
	if err != nil {
		return err
	}
	info, found := find(apps)
	if !found || managed(info) != nil {
		return nil
	}
	var oldPort int
	for _, a := range apps {
		if a.App.Name == target {
			oldPort = a.App.Port
			break
		}
	}
	if newPort > 0 && oldPort == newPort {
		return nil
	}
	f, err := m.ReadShared(ctx, name, config)
	if err != nil {
		return err
	}
	configs := []string{f.Content}
	// A pending edit may remove a backend which is still serving requests.
	if info.Status.Running() {
		old := ssh.Quote(app.PathsOf(m.Env, name).Dir + "/.Caddyfile.before-edit")
		live, err := m.C.Output(ctx, "if [ -f "+old+" ] && [ ! -L "+old+" ]; then cat "+old+"; fi")
		if err != nil {
			return err
		}
		if live != "" {
			configs = append(configs, live)
		}
	}
	for i, raw := range configs {
		bindings, err := parse(raw)
		if err != nil {
			if strings.Contains(raw, "# app: "+target+"\n") {
				return err
			}
			continue
		}
		for _, b := range bindings {
			if (b.App == target && b.Port != newPort) || b.hasExtraPort(oldPort) {
				if i > 0 {
					return fmt.Errorf("%s 的域名变更尚未生效，请先热重载 Caddy", target)
				}
				return fmt.Errorf("%s 仍转发到 %s 的端口 %d，请先解除绑定或修改 Caddyfile 中的后端列表", b.Host, target, oldPort)
			}
		}
	}
	return nil
}

// WriteConfig is the shared-file editor's save operation for managed Caddy.
// Hold on to the first pre-edit version across any number of draft saves.
func WriteConfig(ctx context.Context, id string, m *app.Manager, content string, modTime int64) (app.FileContent, error) {
	info, err := m.Get(ctx, name)
	if err != nil {
		return app.FileContent{}, err
	}
	if managed(info) != nil || info.Current == "" {
		return m.WriteShared(ctx, name, config, content, modTime)
	}
	unlock, ok := deploy.LockApp(id, name)
	if !ok {
		return app.FileContent{}, errors.New("Caddy 正在执行其他操作，请稍后重试")
	}
	defer unlock()
	f, err := m.ReadShared(ctx, name, config)
	if err != nil {
		return f, err
	}
	if !f.Exists {
		return m.WriteShared(ctx, name, config, content, modTime)
	}
	if modTime == 0 || f.ModTime != modTime {
		return app.FileContent{}, app.ErrModified
	}
	if err := apply(ctx, m, info, revision(f.Content), content, false); err != nil {
		return app.FileContent{}, err
	}
	return m.ReadShared(ctx, name, config)
}

// Reload handles Caddy's extra validation and rollback. The caller holds
// the same application lock as deploys and domain edits.
func Reload(ctx context.Context, m *app.Manager) error {
	info, err := m.Get(ctx, name)
	if err != nil {
		return err
	}
	if managed(info) != nil {
		return m.Do(ctx, name, app.ActionReload)
	}
	if info.Current == "" || info.Status.Active != "active" {
		return errors.New("请先发布并启动 Caddy")
	}
	f, err := m.ReadShared(ctx, name, config)
	if err != nil {
		return err
	}
	return apply(ctx, m, info, revision(f.Content), f.Content, true)
}

// A domain edit saves and reloads in one transaction. File-editor and MCP
// writes can be separated from reload, including by a client reconnect.
func apply(ctx context.Context, m *app.Manager, info app.Info, hash, content string, reload bool) error {
	if len(content) > app.MaxEditSize || strings.IndexByte(content, 0) >= 0 {
		return errors.New("Caddyfile 必须是 1 MiB 以内的文本")
	}
	if !strings.HasPrefix(content, header) {
		return errors.New("请保留 Caddyfile 顶部由 Berth 管理的全局配置和管理套接字")
	}
	// The first preview shipped before general reload support. Install its
	// missing ExecReload on the first edit without restarting the service.
	if info.App.ReloadCommand == "" {
		info.App.ReloadCommand = ReloadCommand
		if _, err := m.Update(ctx, info.App); err != nil {
			return err
		}
	}
	p := app.PathsOf(m.Env, name)
	cmd := "set -eu\ncd " + ssh.Quote(p.Shared) + "\nexpected=" + hash + "\n" + `
umask 077
exec 9>.domains.lock
flock -n 9 || { echo '另一位用户正在修改域名，请稍后重试' >&2; exit 1; }
export XDG_DATA_HOME="$PWD/data" XDG_CONFIG_HOME="$PWD/config"
next=$(mktemp .Caddyfile.XXXXXX)
trap 'rm -f "$next"' EXIT
cat > "$next"
actual=$(sha256sum Caddyfile)
[ "${actual%% *}" = "$expected" ] && [ ! -L Caddyfile ] || { echo '配置已更改，请刷新后重试' >&2; exit 1; }
old=../.Caddyfile.before-edit
`
	if hash != revision(content) {
		cmd += `
../current/caddy validate --config "$next" --adapter caddyfile
[ -f "$old" ] || ln Caddyfile "$old"
mv -f "$next" Caddyfile
`
	}
	if reload {
		check := ""
		if hash == revision(content) {
			check = "../current/caddy validate --config Caddyfile --adapter caddyfile && "
		}
		cmd += `
if ` + check + m.Env.Systemctl() + " reload " + ssh.Quote(app.UnitName(name)) + `; then
    rm -f "$old"
else
    if [ -f "$old" ]; then
        mv -f "$old" Caddyfile
        echo '已恢复原配置文件' >&2
    fi
    echo 'Caddy 校验或热重载失败，请查看 Caddy 日志' >&2
    exit 1
fi`
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 105*time.Second)
	defer cancel()
	r, err := m.C.Run(ctx, cmd, strings.NewReader(content))
	if err != nil {
		return fmt.Errorf("应用配置时连接中断，请刷新检查：%w", err)
	}
	if r.Status != 0 {
		return fmt.Errorf("域名配置失败：%s", strings.TrimSpace(r.Stderr))
	}
	return nil
}
