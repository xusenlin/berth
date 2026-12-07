package server

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"

	"github.com/xusenlin/berth/core/ssh"
)

// Directories lists one level, including symlinks that lead to directories.
func Directories(ctx context.Context, c *ssh.Client, dir string) ([]string, error) {
	if !path.IsAbs(dir) || strings.ContainsAny(dir, "\x00\n\r") {
		return nil, errors.New("请输入服务器上的目录绝对路径")
	}
	out, err := c.Output(ctx, "cd "+ssh.Quote(dir)+" && find . -mindepth 1 -maxdepth 1 -xtype d -printf '%f\\0'")
	if err != nil {
		return nil, err
	}
	names := []string{}
	for name := range strings.SplitSeq(out, "\x00") {
		if name != "" && !strings.ContainsAny(name, "\n\r") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}
