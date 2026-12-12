package sshsftp

import (
	"context"
	"io"
	"os"

	"github.com/pkg/sftp"
)

func copyTree(ctx context.Context, fsc *sftp.Client, src, dst string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := fsc.Stat(src)
	if err != nil {
		return mapFileError(err)
	}
	if info.IsDir() {
		if err := fsc.MkdirAll(dst); err != nil {
			return mapFileError(err)
		}
		children, err := fsc.ReadDir(src)
		if err != nil {
			return mapFileError(err)
		}
		for _, child := range children {
			if err := copyTree(ctx, fsc, joinRemote(src, child.Name()), joinRemote(dst, child.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	in, err := fsc.Open(src)
	if err != nil {
		return mapFileError(err)
	}
	defer func() { _ = in.Close() }()
	out, err := fsc.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return mapFileError(err)
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return mapFileError(copyErr)
	}
	if closeErr != nil {
		return mapFileError(closeErr)
	}
	return nil
}
