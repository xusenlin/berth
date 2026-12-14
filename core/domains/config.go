// Package domains manages the Caddy app and its domain bindings over SSH.
package domains

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/xusenlin/berth/core/app"
)

const (
	name   = "caddy"
	config = "Caddyfile"
	socket = "unix//run/berth-caddy.sock"
	header = "# Managed by Berth. Edit in Domains.\n{\n\tadmin " + socket + "|0600\n\tskip_install_trust\n}\n"
)

// Binding records the port as published. An app changing port must not
// silently move the route to a new upstream when another domain is edited.
type Binding struct {
	Host string `json:"host"`
	App  string `json:"app"`
	Port int    `json:"port"`
	// ExtraUpstreams are displayed read-only. Only the first target is editable.
	ExtraUpstreams string `json:"extraUpstreams,omitempty"`
}

var (
	labelRE = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	appRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	// Only the marked sites are managed. Keep the rest of the file verbatim.
	blockRE   = regexp.MustCompile(`(?m)^# app: ([a-z0-9_-]+)[ \t]*\n([a-z0-9.-]+)[ \t]+\{[ \t]*\n((?:[ \t].*\n|\n)*)\}[ \t]*$`)
	proxyRE   = regexp.MustCompile(`(?m)^[ \t]+reverse_proxy[ \t]+127\.0\.0\.1:([0-9]+)((?:[ \t]+[^ \t\n#{}]+)*)[ \t]*[{]?[ \t]*(?:#.*)?$`)
	markerRE  = regexp.MustCompile(`(?m)^# app:`)
	errManual = errors.New("无法识别 Caddyfile 中的托管站点。请保留全局配置，每个 # app: 标记下使用一个域名和一条以本机端口开头的 reverse_proxy，站点内的指令需要缩进")
)

func validHost(host string) bool {
	labels := strings.Split(host, ".")
	if len(host) > 253 || len(labels) < 2 || net.ParseIP(host) != nil {
		return false
	}
	for _, label := range labels {
		if !labelRE.MatchString(label) {
			return false
		}
	}
	return strings.ContainsAny(labels[len(labels)-1], "abcdefghijklmnopqrstuvwxyz")
}

func validTarget(b Binding) bool {
	return appRE.MatchString(b.App) && b.App != name && b.Port > 0 && b.Port <= 65535 && b.Port != 80 && b.Port != 443
}

func (b Binding) hasExtraPort(port int) bool {
	if port <= 0 {
		return false
	}
	for _, addr := range strings.Fields(b.ExtraUpstreams) {
		addr = strings.TrimPrefix(strings.TrimPrefix(addr, "http://"), "https://")
		host, p, err := net.SplitHostPort(addr)
		if err == nil && (host == "127.0.0.1" || host == "localhost" || host == "::1") && p == strconv.Itoa(port) {
			return true
		}
	}
	return false
}

func render(bindings []Binding) string {
	var s strings.Builder
	s.WriteString(header)
	for _, b := range bindings {
		fmt.Fprintf(&s, "\n# app: %s\n%s {\n\treverse_proxy 127.0.0.1:%d\n}\n", b.App, b.Host, b.Port)
	}
	return s.String()
}

// parse reads only the fields controlled by the domain editor. Unrecognized
// marked sites are rejected rather than being dropped on the next save.
func parse(content string) ([]Binding, error) {
	out := []Binding{}
	seen := map[string]bool{}
	if !strings.HasPrefix(content, header) {
		return nil, errManual
	}
	for _, parts := range blockRE.FindAllStringSubmatch(content, -1) {
		proxies := proxyRE.FindAllStringSubmatch(parts[3], 2)
		if len(proxies) != 1 {
			return nil, errManual
		}
		port, _ := strconv.Atoi(proxies[0][1])
		b := Binding{App: parts[1], Host: parts[2], Port: port, ExtraUpstreams: strings.TrimSpace(proxies[0][2])}
		if !validHost(b.Host) || !validTarget(b) || seen[b.Host] {
			return nil, errManual
		}
		seen[b.Host] = true
		out = append(out, b)
	}
	if len(out) != len(markerRE.FindAllStringIndex(content, -1)) {
		return nil, errManual
	}
	return out, nil
}

// patch changes only a site's marker, address and proxy port, preserving
// extra directives (including logs) and unrelated user-defined sites.
func patch(content, previous string, updated []Binding) (string, error) {
	if previous == "" {
		return strings.TrimSuffix(content, "\n") + "\n" + strings.TrimPrefix(render(updated[len(updated)-1:]), header), nil
	}
	blocks := blockRE.FindAllStringSubmatchIndex(content, -1)
	for i, loc := range blocks {
		if content[loc[4]:loc[5]] != previous {
			continue
		}
		if len(updated) < len(blocks) {
			return content[:loc[0]] + strings.TrimPrefix(content[loc[1]:], "\n"), nil
		}
		b := updated[i]
		proxy := proxyRE.FindStringSubmatchIndex(content[loc[6]:loc[7]])
		return content[:loc[2]] + b.App + content[loc[3]:loc[4]] + b.Host +
			content[loc[5]:loc[6]+proxy[2]] + strconv.Itoa(b.Port) + content[loc[6]+proxy[3]:], nil
	}
	return "", app.ErrModified
}

func revision(content string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(content))) }

// previous is empty on create. A nil replacement removes a binding.
func change(bindings []Binding, previous string, replacement *Binding, apps []app.Info) ([]Binding, error) {
	index := slices.IndexFunc(bindings, func(b Binding) bool { return b.Host == previous })
	if previous != "" && index < 0 {
		return nil, app.ErrModified
	}
	if replacement == nil {
		if index < 0 {
			return nil, errors.New("请选择要移除的域名")
		}
		return slices.Delete(bindings, index, index+1), nil
	}
	b := *replacement
	b.ExtraUpstreams = ""
	if index >= 0 {
		b.ExtraUpstreams = bindings[index].ExtraUpstreams
		if b.hasExtraPort(b.Port) && b.Port != bindings[index].Port {
			return nil, errors.New("目标端口已在该域名的负载均衡列表中")
		}
	}
	b.Host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(b.Host), "."))
	if !validHost(b.Host) {
		return nil, errors.New("请输入完整域名，例如 ai.example.com，不含协议、端口、通配符或路径")
	}
	for i, existing := range bindings {
		if i != index && b.Host == existing.Host {
			return nil, errors.New("该域名已经绑定")
		}
	}
	if !validTarget(b) || !slices.ContainsFunc(apps, func(a app.Info) bool {
		return a.Error == "" && a.App.Name == b.App && a.App.Port == b.Port
	}) {
		return nil, errors.New("目标应用不存在或端口已更改，请重新选择")
	}
	if index < 0 {
		return append(bindings, b), nil
	}
	bindings[index] = b
	return bindings, nil
}
