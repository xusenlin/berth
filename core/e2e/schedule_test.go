//go:build e2e

package e2e

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/xusenlin/berth/core/schedule"
	"github.com/xusenlin/berth/core/server"
	"github.com/xusenlin/berth/core/ssh"
)

func TestServerSchedules(t *testing.T) {
	for _, user := range []string{"root", "deploy"} {
		t.Run(user, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			remote := login(t, ctx, user)
			m := schedule.Manager{C: remote.C, Env: remote.Env}
			if m.Env.NeedsLinger() {
				if err := server.EnableLinger(ctx, m.C, m.Env, "berth"); err != nil {
					t.Fatal(err)
				}
			}
			run := func(command string) string {
				t.Helper()
				out, err := m.C.Output(ctx, command)
				if err != nil {
					t.Fatal(err)
				}
				return strings.TrimSpace(out)
			}
			var key [16]byte
			rand.Read(key[:])
			id := hex.EncodeToString(key[:])
			tmp := run("mktemp -d")
			source := tmp + "/demo 'files'"
			dest := m.Env.Home + "/berth-backups/" + id
			defer m.C.Output(ctx, "rm -rf -- "+ssh.Quote(tmp)+" "+ssh.Quote(dest))
			run("mkdir -p " + ssh.Quote(source) + " && echo hello > " + ssh.Quote(source+"/data"))
			task := schedule.Task{ID: id, Name: "每日备份", Kind: "backup", Source: source, Day: "daily", Time: "03:11"}
			if err := m.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
			defer m.Delete(ctx, id)
			run("mkdir -p " + ssh.Quote(dest) + " && touch -d '9 days ago' " + ssh.Quote(dest+"/backup-expired.tar.gz"))
			start := m.Env.Systemctl() + " start berth-task-" + id + ".service"
			run(start)
			run("test ! -e " + ssh.Quote(dest+"/backup-expired.tar.gz"))
			if got := run("tar -xOzf " + ssh.Quote(dest) + "/backup-*.tar.gz ./data"); got != "hello" {
				t.Fatal(got)
			}
			check := func(want bool) {
				t.Helper()
				rows, err := m.List(ctx)
				if err != nil {
					t.Fatal(err)
				}
				for _, r := range rows {
					if r.Task.ID == id {
						if !want || r.Task != task || r.Active != "active" || r.Next == "" || r.Last == "" || r.Result != "success" {
							t.Fatalf("unexpected task: %+v", r)
						}
						return
					}
				}
				if want {
					t.Fatal("missing task")
				}
			}
			check(true)
			task.Day = "Wed"
			task.Kind = "script"
			task.Source = ""
			task.Script = "printf '%s' \"$HOME\" > " + ssh.Quote(source+"/owner")
			if err := m.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
			run(start)
			check(true)
			if got := run("cat " + ssh.Quote(source+"/owner")); got != m.Env.Home {
				t.Fatal(got)
			}
			invalid := task
			invalid.Script = "if then"
			if err := m.Save(ctx, invalid); err == nil {
				t.Fatal("invalid script accepted")
			}
			check(true)
			if err := m.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			check(false)
			run("test -f " + ssh.Quote(dest) + "/backup-*.tar.gz")
		})
	}
}
