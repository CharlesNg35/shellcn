package webdav

import (
	"context"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

type davProps interface {
	ETag() string
	ContentType() string
}

// Details shows the PROPFIND properties a WebDAV client's Info panel does.
func (c *Client) Details(_ context.Context, p string) ([]filesystem.DetailSection, error) {
	info, err := c.client.Stat(p)
	if err != nil {
		return nil, err
	}
	var rows filesystem.Rows
	if props, ok := info.(davProps); ok {
		rows.Add("Content type", props.ContentType())
		rows.Mono("ETag", trimETag(props.ETag()))
	}
	return rows.Section("WebDAV"), nil
}

func trimETag(tag string) string {
	if len(tag) >= 2 && tag[0] == '"' && tag[len(tag)-1] == '"' {
		return tag[1 : len(tag)-1]
	}
	return tag
}

var _ filesystem.Detailer = (*Client)(nil)
