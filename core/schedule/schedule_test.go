package schedule

import (
	"path"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBackupDirectory(t *testing.T) {
	id := strings.Repeat("a", 32)
	for _, tc := range []struct{ name, label string }{
		{" 每日数据备份 ", "每日数据备份"},
		{"../a/b\\c\nx", "_a_b_c_x"},
		{"..", "备份"},
		{strings.Repeat("备", 80), strings.Repeat("备", 74)},
	} {
		got := BackupDirectory("/root", tc.name, id)
		if got != "/root/berth-backups/"+tc.label+"-"+id || !utf8.ValidString(got) || len(path.Base(got)) > 255 {
			t.Errorf("unexpected path %q", got)
		}
	}
	// IDs sharing even 31 characters must still produce distinct paths.
	if BackupDirectory("/root", "同名", id) == BackupDirectory("/root", "同名", id[:31]+"b") {
		t.Fatal("two tasks have the same directory")
	}
}
