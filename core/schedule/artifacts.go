package schedule

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/xusenlin/berth/core/ssh"
)

// Artifact describes a completed file published by a scheduled task.
type Artifact struct {
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	remotePath string
}

// Search the original ID directory and every name used by this task. NUL
// delimiters keep arbitrary filenames intact. Only one record crosses SSH.
const latestFunction = `
latest() {
  for d in "$backups/$1" "$backups"/*-"$1"; do
    [ -d "$d" ] && [ ! -L "$d" ] || continue
    find "$d" -maxdepth 1 -type f -name 'backup-*.tar.gz' -printf '%T@ %s %p\0'
    if [ -d "$d/artifacts" ] && [ ! -L "$d/artifacts" ]; then
      find "$d/artifacts" -maxdepth 1 -type f ! -name '.*' -printf '%T@ %s %p\0'
    fi
  done | LC_ALL=C sort -zrn | head -z -n 1 | base64 -w0
}
`

func (m Manager) artifactLookup() string {
	return "backups=" + ssh.Quote(path.Join(m.Env.Home, "berth-backups")) + "\n" + latestFunction
}

func parseArtifact(encoded string) (*Artifact, error) {
	if encoded == "" {
		return nil, nil
	}
	record, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	parts := strings.SplitN(strings.TrimSuffix(string(record), "\x00"), " ", 3)
	if len(parts) != 3 || !path.IsAbs(parts[2]) {
		return nil, errors.New("备份文件信息无效")
	}
	size, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || size < 0 {
		return nil, errors.New("备份大小无效")
	}
	return &Artifact{Name: path.Base(parts[2]), Size: size, remotePath: parts[2]}, nil
}

func (m Manager) Latest(ctx context.Context, id string) (*Artifact, error) {
	if !idPattern.MatchString(id) {
		return nil, errors.New("任务 ID 无效")
	}
	out, err := m.run(ctx, m.artifactLookup()+"[ -f \"$store/"+id+".json\" ] || { echo '定时任务不存在' >&2; exit 1; }\nlatest "+id+"\n")
	if err != nil {
		return nil, err
	}
	return parseArtifact(out)
}

// DownloadProgress counts bytes written for the artifact resolved at download time.
type DownloadProgress struct {
	Name    string `json:"name"`
	Written int64  `json:"written"`
	Total   int64  `json:"total"`
}

type downloadWriter struct {
	dst        io.Writer
	progress   DownloadProgress
	lastUpdate time.Time
	report     func(DownloadProgress)
}

func (w *downloadWriter) Write(p []byte) (int, error) {
	n, err := w.dst.Write(p)
	w.progress.Written += int64(n)
	if w.report != nil && n > 0 && w.progress.Written < w.progress.Total && time.Since(w.lastUpdate) >= 150*time.Millisecond {
		w.lastUpdate = time.Now()
		w.report(w.progress)
	}
	return n, err
}

// Download publishes the local file only after SSH and the size check succeed.
func (m Manager) Download(ctx context.Context, a *Artifact, dest string) error {
	return m.DownloadWithProgress(ctx, a, dest, nil)
}

// DownloadWithProgress reports completion only after publishing the local file.
func (m Manager) DownloadWithProgress(ctx context.Context, a *Artifact, dest string, report func(DownloadProgress)) error {
	if a == nil || a.remotePath == "" {
		return errors.New("没有可下载的备份")
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".berth-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	cmd := "file=" + ssh.Quote(a.remotePath) + "\n[ -f \"$file\" ] && [ ! -L \"$file\" ] || { echo '备份文件已不存在' >&2; exit 1; }; exec cat -- \"$file\""
	w := downloadWriter{dst: tmp, progress: DownloadProgress{Name: a.Name, Total: a.Size}, report: report}
	if report != nil {
		report(w.progress)
	}
	res, err := m.C.Pipe(ctx, cmd, nil, func(r io.Reader) error {
		_, err := io.Copy(&w, r)
		return err
	})
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if res.Status != 0 {
		return &ssh.ExitError{Status: res.Status, Stderr: res.Stderr}
	}
	if closeErr != nil {
		return closeErr
	}
	if w.progress.Written != a.Size {
		return fmt.Errorf("备份文件大小已变化（预期 %d 字节，实际 %d 字节），请重试", a.Size, w.progress.Written)
	}
	if err := os.Rename(tmp.Name(), dest); err != nil {
		return err
	}
	if report != nil {
		report(w.progress)
	}
	return nil
}

// Scripts write into a private staging directory. A failed run cannot replace
// the last successful file. Named outputs are published by same-filesystem rename.
func scriptWithArtifacts(script, dest string) string {
	return "set -e\nout=" + ssh.Quote(path.Join(dest, "artifacts")) + `
mkdir -p -- "$out"
BERTH_BACKUP_DIR=$(mktemp -d "$out/.run.XXXXXXXX")
export BERTH_BACKUP_DIR
trap 'rm -rf -- "$BERTH_BACKUP_DIR"' EXIT
(
set +e
` + script + `
)
for file in "$BERTH_BACKUP_DIR"/*; do
  [ -f "$file" ] && [ ! -L "$file" ] || continue
  mv -fT -- "$file" "$out/${file##*/}"
done
`
}
