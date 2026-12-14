package domains

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/xusenlin/berth/core/app"
	"github.com/xusenlin/berth/core/deploy"
	"github.com/xusenlin/berth/core/server"
)

func TestEmbeddedArchives(t *testing.T) {
	for _, arch := range []string{"x86_64", "aarch64"} {
		file, sum := archive(arch)
		path := "bundle/" + file
		data, err := bundle.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != sum {
			t.Fatalf("%s checksum: %v", file, err)
		}
		pkg, err := deploy.Inspect(path, name)
		if err != nil || pkg.Arch != arch {
			t.Fatalf("%s: %v %v", file, pkg, err)
		}
	}
	if file, _ := archive("unsupported"); file != "" {
		t.Fatal("unrecognized architecture")
	}
}

func TestManagedApp(t *testing.T) {
	env := server.Env{Home: "/root", Mode: server.ModeRoot, Arch: "aarch64", Systemd: true}
	a := spec(env)
	if supported(env) != nil || a.Normalize() != nil || managed(app.Info{App: a}) != nil {
		t.Fatalf("bad spec %+v", a)
	}
	env.Mode = server.ModeUser
	if supported(env) == nil {
		t.Fatal("accepted user service")
	}
	a.Preset = "generic"
	if managed(app.Info{App: a}) == nil {
		t.Fatal("would take over existing caddy")
	}
}

func TestBindings(t *testing.T) {
	apps := []app.Info{{App: app.App{Name: "api", Port: 8080}}}
	b := Binding{Host: " Api.Example.com. ", App: "api", Port: 8080}
	list, err := change(nil, "", &b, apps)
	if err != nil || list[0].Host != "api.example.com" {
		t.Fatal(list, err)
	}
	if _, err := change(list, "", &b, apps); err == nil {
		t.Fatal("duplicate")
	}
	b.Host = "other.example.com"
	list, err = change(list, "", &b, apps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := change(list, list[0].Host, &b, apps); err == nil {
		t.Fatal("duplicate edit")
	}
	raw := render(list)
	got, err := parse(raw)
	if err != nil || !slices.Equal(got, list) {
		t.Fatal(got, err)
	}
	for _, manual := range []string{"", raw + "# app: bad\n", strings.Replace(raw, "8080", "443", 1), strings.Replace(raw, "other.", "api.", 1), strings.Replace(raw, "reverse_proxy", "respond", 1)} {
		if _, err := parse(manual); err == nil {
			t.Fatalf("accepted modified file %q", manual)
		}
	}
	got, err = change(got, b.Host, nil, nil)
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	for _, host := range []string{"", "localhost", "*.example.com", "foo..com", "https://a.com", "a.com/", "foo.com:8443", "foo.com\nimport other", "127.0.0.1", "-www.site", "x-.io", strings.Repeat("x", 64) + ".com"} {
		b.Host = host
		if _, err := change(nil, "", &b, apps); err == nil {
			t.Fatalf("accepted %q", host)
		}
	}
	b.Host = "other.example.com"
	for _, port := range []int{0, 80, 443, 9000, 65536} {
		b.Port = port
		if _, err := change(nil, "", &b, apps); err == nil {
			t.Fatalf("accepted unexpected port %d", port)
		}
	}
}

func TestPatchPreservesCustomConfiguration(t *testing.T) {
	b := Binding{Host: "demo.internal", App: "demo", Port: 8080}
	custom := "\nmanual.internal {\n\trespond 204\n}\n"
	extra := "\tlog\n\theader X-Demo one\n"
	raw := strings.Replace(render([]Binding{b}), "\treverse_proxy", extra+"\treverse_proxy", 1) + custom
	list, err := parse(raw)
	if err != nil || len(list) != 1 || list[0] != b {
		t.Fatal(list, err)
	}
	other := Binding{Host: "new.internal", App: "new", Port: 8081}
	edited, err := patch(raw, b.Host, []Binding{other})
	if err != nil || !strings.Contains(edited, extra) || !strings.HasSuffix(edited, custom) {
		t.Fatal(edited, err)
	}
	list, err = parse(edited)
	if err != nil || len(list) != 1 || list[0] != other {
		t.Fatal(list, err)
	}
	added, err := patch(edited, "", []Binding{other, b})
	if err != nil || !strings.HasPrefix(added, edited) {
		t.Fatal(added, err)
	}
	removed, err := patch(added, other.Host, []Binding{b})
	if err != nil || !strings.Contains(removed, custom) || strings.Contains(removed, other.Host) {
		t.Fatal(removed, err)
	}
}

func TestManagedLoadBalancing(t *testing.T) {
	raw := header + `
# app: api
api.example.com {
	rate_limit {
		zone api_ip {
			key {client_ip}
			events 100
			window 1m
		}
	}
	reverse_proxy 127.0.0.1:8080 127.0.0.1:8081 [::1]:8082 backend.example.com:8083 { # replicas
		lb_policy round_robin
	}
}
`
	list, err := parse(raw)
	if err != nil || len(list) != 1 || !list[0].hasExtraPort(8081) || !list[0].hasExtraPort(8082) || list[0].hasExtraPort(8083) {
		t.Fatal(list, err)
	}
	apps := []app.Info{{App: app.App{Name: "replica", Port: 8081}}, {App: app.App{Name: "new", Port: 8084}}}
	old := list[0].Host
	if _, err := change(list, old, &Binding{Host: old, App: "replica", Port: 8081}, apps); err == nil {
		t.Fatal("duplicate upstream accepted")
	}
	next := Binding{Host: "new.example.com", App: "new", Port: 8084}
	list, err = change(list, old, &next, apps)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := patch(raw, old, list)
	want := strings.NewReplacer("# app: api", "# app: new", old, next.Host, ":8080", ":8084").Replace(raw)
	if err != nil || edited != want {
		t.Fatal(edited, err)
	}
	if parsed, err := parse(edited); err != nil || !slices.Equal(parsed, list) {
		t.Fatal(parsed, err)
	}
}
