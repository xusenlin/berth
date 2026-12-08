//go:build e2e

package e2e

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
			legacyDir := m.Env.Home + "/berth-backups/" + id
			dest := m.Env.Home + "/berth-backups/每日备份-" + id
			defer m.C.Output(ctx, "rm -rf -- "+ssh.Quote(tmp)+" "+ssh.Quote(dest)+" "+ssh.Quote(legacyDir))
			run("mkdir -p " + ssh.Quote(source) + " && echo hello > " + ssh.Quote(source+"/data"))
			task := schedule.Task{ID: id, Name: "每日备份", Kind: "backup", Source: source, Day: "daily", Time: "03:11"}
			if err := m.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
			defer m.Delete(ctx, id)
			if latest, err := m.Latest(ctx, id); err != nil || latest != nil {
				t.Fatalf("new task artifact: %+v, %v", latest, err)
			}
			localFile := filepath.Join(t.TempDir(), "download")
			downloadLatest := func() (*schedule.Artifact, []byte) {
				t.Helper()
				a, err := m.Latest(ctx, id)
				if err != nil || a == nil {
					t.Fatalf("latest: %+v %v", a, err)
				}
				var updates []schedule.DownloadProgress
				if err := m.DownloadWithProgress(ctx, a, localFile, func(p schedule.DownloadProgress) { updates = append(updates, p) }); err != nil {
					t.Fatal(err)
				}
				if len(updates) < 2 || updates[0].Written != 0 || updates[len(updates)-1].Written != a.Size {
					t.Fatalf("incomplete progress: %+v", updates)
				}
				var previous int64
				for _, p := range updates {
					if p.Name != a.Name || p.Total != a.Size || p.Written < previous || p.Written > p.Total {
						t.Fatalf("invalid progress: %+v", p)
					}
					previous = p.Written
				}
				if a.Size > 1<<20 && len(updates) < 3 {
					t.Fatal("missing intermediate progress")
				}
				content, err := os.ReadFile(localFile)
				if err != nil {
					t.Fatal(err)
				}
				return a, content
			}
			run("mkdir -p " + ssh.Quote(dest) + " && touch -d '9 days ago' " + ssh.Quote(dest+"/backup-expired.tar.gz"))
			start := m.Env.Systemctl() + " start berth-task-" + id + ".service"
			run("dd if=/dev/urandom of=" + ssh.Quote(source+"/sample") + " bs=1M count=2 status=none")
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
			task.BackupDir = dest
			check(true)
			archive, compressed := downloadLatest()
			if got := run("sha256sum " + ssh.Quote(dest+"/"+archive.Name)); strings.Fields(got)[0] != fmt.Sprintf("%x", sha256.Sum256(compressed)) {
				t.Fatal("downloaded archive differs from server")
			}

			// Pre-upgrade metadata has no backupDir. Re-saving installs the
			// named destination without moving the old archives.
			task.BackupDir = ""
			legacy, err := json.Marshal(task)
			if err != nil {
				t.Fatal(err)
			}
			meta := m.Env.UnitDir() + "/berth-tasks/" + id + ".json"
			run("printf '%s\\n' " + ssh.Quote(string(legacy)) + " > " + ssh.Quote(meta))
			run("mkdir -p " + ssh.Quote(legacyDir) + " && touch " + ssh.Quote(legacyDir+"/backup-existing.tar.gz"))
			task.BackupDir = legacyDir
			check(true)
			if err := m.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
			task.BackupDir = dest
			check(true)
			run("test -f " + ssh.Quote(legacyDir+"/backup-existing.tar.gz"))

			task.BackupDir = dest
			task.Day = "Wed"
			task.Kind = "script"
			task.Source = ""
			task.Script = "printf '%s' \"$HOME\" > " + ssh.Quote(source+"/owner") + "\nprintf 'snapshot' > \"$BERTH_BACKUP_DIR/my backup.sql\""
			if err := m.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
			run(start)
			check(true)
			if got := run("cat " + ssh.Quote(source+"/owner")); got != m.Env.Home {
				t.Fatal(got)
			}
			latest, content := downloadLatest()
			if latest.Name != "my backup.sql" || string(content) != "snapshot" {
				t.Fatalf("script artifact: %+v %q", latest, content)
			}
			rows, err := m.List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, row := range rows {
				if row.Task.ID == id && row.Latest != nil && row.Latest.Name == latest.Name {
					found = true
				}
			}
			if !found {
				t.Fatal("latest missing from task list")
			}
			invalid := task
			invalid.Script = "if then"
			if err := m.Save(ctx, invalid); err == nil {
				t.Fatal("invalid script accepted")
			}
			check(true)
			task.Script = "echo partial > \"$BERTH_BACKUP_DIR/my backup.sql\"\nexit 1"
			if err := m.Save(ctx, task); err != nil {
				t.Fatal(err)
			}
			if _, err := m.C.Output(ctx, start); err == nil {
				t.Fatal("expected script failure")
			}
			latest, content = downloadLatest()
			if string(content) != "snapshot" {
				t.Fatalf("failed run published %q", content)
			}
			run("rm -- " + ssh.Quote(dest+"/artifacts/"+latest.Name))
			if err := m.Download(ctx, latest, localFile); err == nil {
				t.Fatal("missing artifact download succeeded")
			}
			previous, err := os.ReadFile(localFile)
			if err != nil || string(previous) != "snapshot" {
				t.Fatal("failed download replaced local file")
			}
			if err := m.Delete(ctx, id); err != nil {
				t.Fatal(err)
			}
			check(false)
			run("test -f " + ssh.Quote(dest) + "/backup-*.tar.gz")
		})
	}
}
