//go:build e2e

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/xusenlin/berth/core/app"
	"github.com/xusenlin/berth/core/deploy"
	"github.com/xusenlin/berth/core/domains"
	"github.com/xusenlin/berth/core/server"
	"github.com/xusenlin/berth/core/ssh"
)

func TestDomains(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	host, port := addr()
	c, err := ssh.Dial(ctx, ssh.Target{Host: host, Port: port, User: "root", Auth: ssh.AuthPassword, Secret: "berth"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	env, err := server.Detect(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	m := &app.Manager{C: c, Env: env}
	d := &deploy.Deployer{ServerID: "domains", M: m}
	state := func() domains.DomainState {
		t.Helper()
		s, err := domains.State(ctx, m)
		if err != nil || s.Problem != "" {
			t.Fatalf("domains: %+v %v", s, err)
		}
		return s
	}
	if s := state(); s.Release != "" {
		t.Fatal("expected a clean test server")
	}
	if _, err := m.Create(ctx, app.App{Name: "domain-test", Entry: "testapp", Port: 18070, Args: "--http=127.0.0.1:{{port}}", Health: app.Health{Type: app.HealthHTTP, Path: "/health"}}); err != nil {
		t.Fatal(err)
	}
	defer m.Delete(ctx, "domain-test")
	if _, err := d.Deploy(ctx, "domain-test", build(t, env.Arch, "domain-test", false), nil); err != nil {
		t.Fatal(err)
	}
	res, err := domains.Install(ctx, d, "", nil)
	if err != nil {
		t.Fatalf("install: %v %s", err, res.Logs)
	}
	defer m.Delete(ctx, "caddy")
	s := state()
	if !s.Running || s.Release != res.Release || len(s.Bindings) != 0 {
		t.Fatalf("initial: %+v", s)
	}
	used, err := m.UsedPorts(ctx, "")
	if err != nil || !used[80] || !used[443] {
		t.Fatal("missing Caddy port reservations", err)
	}
	st, _ := m.Status(ctx, "caddy")
	if _, err := domains.Install(ctx, d, "", nil); err == nil {
		t.Fatal("unexpected reinstall")
	}
	b := domains.Binding{Host: "demo.internal", App: "domain-test", Port: 18070}
	if err := domains.Change(ctx, d.ServerID, m, s.Revision, "", &b); err != nil {
		t.Fatal(err)
	}
	if err := domains.Change(ctx, d.ServerID, m, s.Revision, b.Host, nil); err == nil {
		t.Fatal("accepted stale revision")
	}
	s = state()
	if len(s.Bindings) != 1 || s.Bindings[0] != b || s.Certificates[b.Host].Expires != "" {
		t.Fatalf("local certificate should be untrusted: %+v", s)
	}
	// Use only the isolated test server's private CA for this test.
	request := " --noproxy '*' --cacert " + ssh.Quote(app.PathsOf(env, "caddy").Shared+"/data/caddy/pki/authorities/local/root.crt") + " --resolve demo.internal:443:127.0.0.1 https://demo.internal/health"
	cmd := "curl --retry 4 --retry-delay 1 --retry-all-errors -fsS" + request
	if out, err := c.Output(ctx, cmd); err != nil || strings.TrimSpace(out) != "ok domain-test" {
		t.Fatalf("proxy: %q %v", out, err)
	}
	if err := domains.ProtectTarget(ctx, m, b.App, 0); err == nil {
		t.Fatal("allowed deletion of bound target")
	}
	if err := domains.ProtectTarget(ctx, m, b.App, 8081); err == nil {
		t.Fatal("allowed port change of bound target")
	}
	if err := domains.ProtectTarget(ctx, m, b.App, b.Port); err != nil {
		t.Fatal(err)
	}
	if !state().Certificates[b.Host].Invalid {
		t.Fatal("expected an untrusted private CA")
	}
	// Same file and reload paths as the MCP tools, without a second
	// concurrent Caddy installation in the services test suite.
	read := func() app.FileContent {
		t.Helper()
		f, err := m.ReadShared(ctx, "caddy", "Caddyfile")
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	write := func(content string) {
		t.Helper()
		if _, err := domains.WriteConfig(ctx, d.ServerID, m, content, read().ModTime); err != nil {
			t.Fatal(err)
		}
	}
	valid := strings.Replace(read().Content, "\treverse_proxy", "\tlog\n\theader X-Reload yes\n\treverse_proxy", 1)
	write(valid)
	if err := domains.Reload(ctx, m); err != nil {
		t.Fatal(err)
	}
	if out, err := c.Output(ctx, cmd+" -D -"); err != nil || !strings.Contains(strings.ToLower(out), "x-reload: yes") {
		t.Fatal("reload did not take effect", out, err)
	}
	// Mirror an agent adding a second instance and limiting each client IP.
	replica := app.App{Name: "domain-replica", Entry: "testapp", Port: 18071, Args: "--http=127.0.0.1:{{port}}", Health: app.Health{Type: app.HealthHTTP, Path: "/health"}}
	if _, err := m.Create(ctx, replica); err != nil {
		t.Fatal(err)
	}
	defer m.Delete(ctx, replica.Name)
	if _, err := d.Deploy(ctx, replica.Name, build(t, env.Arch, "replica", false), nil); err != nil {
		t.Fatal(err)
	}
	limited := strings.Replace(valid, "reverse_proxy 127.0.0.1:18070", `rate_limit {
		zone demo_api {
			key {client_ip}
			events 2
			window 1m
		}
	}
	reverse_proxy 127.0.0.1:18070 127.0.0.1:18071 {
		lb_policy round_robin
	}`, 1)
	write(limited)
	if err := domains.Reload(ctx, m); err != nil {
		t.Fatal(err)
	}
	if s := state(); len(s.Bindings) != 1 || s.Bindings[0].ExtraUpstreams != "127.0.0.1:18071" {
		t.Fatalf("load balancing: %+v", s)
	}
	if err := domains.ProtectTarget(ctx, m, replica.Name, 0); err == nil {
		t.Fatal("allowed deletion of replica")
	}
	curl := "curl -sS" + request
	hits := map[string]int{}
	for range 2 {
		out, err := c.Output(ctx, curl)
		if err != nil {
			t.Fatal(err)
		}
		hits[strings.TrimSpace(out)]++
	}
	if hits["ok domain-test"] != 1 || hits["ok replica"] != 1 {
		t.Fatalf("round robin: %v", hits)
	}
	if out, err := c.Output(ctx, curl+" -D -"); err != nil || !strings.Contains(out, " 429 ") || !strings.Contains(strings.ToLower(out), "retry-after:") {
		t.Fatal("rate limit", out, err)
	}
	if out, err := c.Output(ctx, curl+" --interface 127.0.0.2"); err != nil || !strings.HasPrefix(out, "ok ") {
		t.Fatal("second client", out, err)
	}
	write(valid)
	if err := domains.ProtectTarget(ctx, m, replica.Name, 0); err == nil {
		t.Fatal("allowed deletion of replica before reload")
	}
	if err := domains.Reload(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := domains.ProtectTarget(ctx, m, replica.Name, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := domains.WriteConfig(ctx, d.ServerID, m, valid+"\ninvalid {\n", read().ModTime); err == nil || read().Content != valid {
		t.Fatal("invalid draft replaced live configuration")
	}
	write(valid + "\n# another edit\n")
	// The syntax is valid but the upstream already holds this listener.
	write(valid + "\nhttp://127.0.0.1:18070 {\n\trespond 204\n}\n")
	if err := domains.Reload(ctx, m); err == nil || read().Content != valid {
		t.Fatalf("invalid reload did not restore last good file: %v", err)
	}
	s = state()
	b.Host = "two.internal"
	if err := domains.Change(ctx, d.ServerID, m, s.Revision, "demo.internal", &b); err != nil {
		t.Fatal(err)
	}
	s = state()
	if len(s.Bindings) != 1 || s.Bindings[0] != b {
		t.Fatalf("edit: %+v", s)
	}
	if err := domains.Change(ctx, d.ServerID, m, s.Revision, b.Host, nil); err != nil {
		t.Fatal(err)
	}
	if s = state(); len(s.Bindings) != 0 {
		t.Fatalf("remove: %+v", s)
	}
	if err := domains.ProtectTarget(ctx, m, b.App, 0); err != nil {
		t.Fatal(err)
	}
	if after, err := m.Status(ctx, "caddy"); err != nil || after.PID != st.PID || after.PID == 0 {
		t.Fatal("reload restarted caddy", err)
	}
	if err := domains.Change(ctx, d.ServerID, m, s.Revision, "", &b); err != nil {
		t.Fatal(err)
	}
	before := state()
	updated, err := domains.Install(ctx, d, s.Release, nil)
	if err != nil || updated.Release == s.Release {
		t.Fatalf("upgrade: %v %+v", err, updated)
	}
	if s = state(); !s.Running || s.Revision != before.Revision || len(s.Bindings) != 1 {
		t.Fatalf("lost bindings on upgrade: %+v", s)
	}
	// A refused reload must leave the on-disk configuration intact.
	if _, err := c.Output(ctx, "mv /run/berth-caddy.sock /run/berth-caddy.sock.test"); err != nil {
		t.Fatal(err)
	}
	if err := domains.Change(ctx, d.ServerID, m, s.Revision, b.Host, nil); err == nil {
		t.Fatal("reload unexpectedly succeeded")
	}
	if after := state(); after.Revision != s.Revision {
		t.Fatal("failed reload changed persisted bindings")
	}
}
