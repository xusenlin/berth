// Package schedule manages one-shot services and calendar timers on a server.
package schedule

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xusenlin/berth/core/server"
	"github.com/xusenlin/berth/core/ssh"
)

// Task is stored on the server alongside its timer and service.
type Task struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Time   string `json:"time"`   // HH:MM, in the server's timezone
	Day    string `json:"day"`    // daily or a three-letter weekday
	Kind   string `json:"kind"`   // backup or script
	Source string `json:"source"` // absolute directory for a backup
	Script string `json:"script"`
	// BackupDir is the destination of the currently installed script. Save always recomputes it.
	BackupDir string `json:"backupDir,omitempty"`
}

type TaskStatus struct {
	Latest *Artifact `json:"latest,omitempty"`
	Task   Task      `json:"task"`
	Active string    `json:"active"`
	Next   string    `json:"next"`
	Last   string    `json:"last"`
	Result string    `json:"result"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (t Task) calendar() (string, error) {
	if !idPattern.MatchString(t.ID) {
		return "", errors.New("任务 ID 无效")
	}
	if strings.TrimSpace(t.Name) == "" || len([]rune(t.Name)) > 80 {
		return "", errors.New("任务名称需要 1 到 80 个字")
	}
	if _, err := time.Parse("15:04", t.Time); err != nil || len(t.Time) != 5 {
		return "", errors.New("请选择有效的执行时间")
	}
	calendar := "*-*-* " + t.Time + ":00"
	switch t.Day {
	case "daily":
	case "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun":
		calendar = t.Day + " " + calendar
	default:
		return "", errors.New("执行周期无效")
	}
	switch t.Kind {
	case "script":
		if len(t.Script) > 32768 || strings.TrimSpace(t.Script) == "" || strings.ContainsRune(t.Script, 0) {
			return "", errors.New("请输入有效的 shell 脚本（最多 32 KiB）")
		}
	case "backup":
		if !path.IsAbs(t.Source) || strings.ContainsAny(t.Source, "\x00\n\r") {
			return "", errors.New("备份目录必须是服务器上的绝对路径")
		}
	default:
		return "", errors.New("任务类型无效")
	}
	return calendar, nil
}

// BackupDirectory returns the same path for the editor preview and the installed
// script. Reserve bytes for the full ID within Linux's 255-byte filename limit.
func BackupDirectory(home, name, id string) string {
	if !idPattern.MatchString(id) || strings.TrimSpace(name) == "" {
		return ""
	}
	var prefix strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if r == '/' || r == '\\' || unicode.IsControl(r) {
			r = '_'
		}
		if prefix.Len()+utf8.RuneLen(r) > 255-1-len(id) {
			break
		}
		prefix.WriteRune(r)
	}
	label := strings.Trim(prefix.String(), ". ")
	if label == "" {
		label = "备份"
	}
	return path.Join(home, "berth-backups", label+"-"+id)
}

// Resolve both paths so a symlink cannot put the archive inside its own source.
func backupPaths(source, dest string) string {
	return `source=$(realpath -e -- ` + ssh.Quote(source) + `)
[ -d "$source" ] || { echo '备份源必须是目录' >&2; exit 1; }
dest=$(realpath -m -- ` + ssh.Quote(dest) + `)
case "$dest/" in "${source%/}/"*) echo '备份目录包含输出目录' >&2; exit 1;; esac
`
}

// Publish the completed archive before expiring older ones.
const archiveDirectory = `mkdir -p -- "$dest"
tmp=$(mktemp "$dest/.partial.XXXXXXXX")
trap 'rm -f -- "$tmp"' EXIT
trap 'exit 1' HUP INT TERM
if tar --version 2>/dev/null | grep -q 'GNU tar'; then
  if command -v pigz >/dev/null 2>&1; then
    tar -I 'pigz -1' -cf "$tmp" -C "$source" .
  else
    tar -I 'gzip -1' -cf "$tmp" -C "$source" .
  fi
else
  tar -czf "$tmp" -C "$source" .
fi
mv -- "$tmp" "$dest/backup-$(date -u +%Y%m%dT%H%M%SZ)-${tmp##*.}.tar.gz"
find "$dest" -maxdepth 1 -type f -name 'backup-*.tar.gz' -mmin +10080 -delete
`

//go:embed install.sh
var installTimer string

type Manager struct {
	C   *ssh.Client
	Env server.Env
}

func (m Manager) run(ctx context.Context, script string) (string, error) {
	if !m.Env.Systemd {
		return "", errors.New("服务器没有运行 systemd")
	}
	preamble := "set -eu\numask 077\nunits=" + ssh.Quote(m.Env.UnitDir()) + "\nstore=\"$units/berth-tasks\"\nctl() { " + m.Env.Systemctl() + " \"$@\"; }\n"
	r, err := m.C.Run(ctx, "sh -s", strings.NewReader(preamble+script))
	if err != nil {
		return "", err
	}
	if r.Status != 0 {
		return "", fmt.Errorf("管理定时任务失败：%s", (&ssh.ExitError{Status: r.Status, Stderr: r.Stderr}).Error())
	}
	return r.Stdout, nil
}

func (m Manager) List(ctx context.Context) ([]TaskStatus, error) {
	out, err := m.run(ctx, m.artifactLookup()+`[ -d "$store" ] || exit 0
exec 9<"$store"
flock -s 9
for file in "$store"/*.json; do
 [ -f "$file" ] || continue
 id=${file##*/}; unit=berth-task-${id%.json}
 cat "$file"
 ctl show "$unit.timer" -p ActiveState -p NextElapseUSecRealtime
 ctl show "$unit.service" -p Result -p ExecMainExitTimestamp
 printf 'Latest='
 latest "${id%.json}"
 echo
 echo
done
`)
	if err != nil {
		return nil, err
	}
	rows := []TaskStatus{}
	for _, block := range strings.Split(strings.TrimSpace(out), "\n\n") {
		if block == "" {
			continue
		}
		lines := strings.Split(block, "\n")
		var row TaskStatus
		if err := json.Unmarshal([]byte(lines[0]), &row.Task); err != nil {
			return nil, fmt.Errorf("读取任务配置：%w", err)
		}
		if row.Task.Kind == "backup" && row.Task.BackupDir == "" {
			// Older scripts still write to the ID-only directory until saved again.
			row.Task.BackupDir = path.Join(m.Env.Home, "berth-backups", row.Task.ID)
		}
		for _, line := range lines[1:] {
			key, value, _ := strings.Cut(line, "=")
			switch key {
			case "Latest":
				row.Latest, err = parseArtifact(value)
				if err != nil {
					return nil, err
				}
			case "ActiveState":
				row.Active = value
			case "NextElapseUSecRealtime":
				row.Next = value
			case "ExecMainExitTimestamp":
				row.Last = value
			case "Result":
				row.Result = value
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (m Manager) Save(ctx context.Context, t Task) error {
	calendar, err := t.calendar()
	if err != nil {
		return err
	}
	taskDir := m.Env.UnitDir() + "/berth-tasks"
	script := strings.ReplaceAll(t.Script, "\r\n", "\n")
	check := ""
	t.BackupDir = BackupDirectory(m.Env.Home, t.Name, t.ID)
	if t.Kind == "backup" {
		check = backupPaths(t.Source, t.BackupDir)
		script = "set -eu\numask 077\n" + check + archiveDirectory
	} else {
		script = scriptWithArtifacts(script, t.BackupDir)
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	// The shell reads the script file. No user command enters ExecStart.
	scriptPath := strings.NewReplacer(`\`, `\\`, `"`, `\"`, `%`, `%%`, `$`, `$$`).Replace(taskDir + "/" + t.ID + ".sh")
	service := "[Unit]\nDescription=Berth task " + t.ID + "\n[Service]\nType=oneshot\nWorkingDirectory=~\nUMask=0077\n"
	if m.Env.Mode == server.ModeRoot {
		service += "User=root\n"
	}
	service += "ExecStart=/bin/sh \"" + scriptPath + "\"\n"
	timer := "[Unit]\nDescription=Berth timer " + t.ID + "\n[Timer]\nOnCalendar=" + calendar + "\nPersistent=true\n[Install]\nWantedBy=timers.target\n"
	vars := "id=" + t.ID + "\nscript=" + ssh.Quote(script) + "\nmeta=" + ssh.Quote(string(data)) +
		"\nservice=" + ssh.Quote(service) + "\ntimer=" + ssh.Quote(timer) + "\n"
	_, err = m.run(ctx, check+vars+installTimer)
	return err
}

func (m Manager) Delete(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("任务 ID 无效")
	}
	_, err := m.run(ctx, "id="+id+`
[ -d "$store" ] || exit 0
exec 9<"$store"
flock -x 9
[ -f "$store/$id.json" ] || exit 0
unit=berth-task-$id
if [ -f "$units/$unit.timer" ]; then ctl disable --now "$unit.timer"; fi
rm -f "$units/$unit.timer" "$units/$unit.service" "$store/$id.sh"
ctl daemon-reload
rm -f "$store/$id.json"
`)
	return err
}
