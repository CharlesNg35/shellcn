package s3compat

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestObjectDetailsListWhatAnInfoPanelShows(t *testing.T) {
	var where filesystem.Rows
	where.Add("Bucket", "bucket")
	out := &awss3.HeadObjectOutput{
		ETag:                      aws.String(`"abc123"`),
		VersionId:                 aws.String("v-1"),
		StorageClass:              types.StorageClassGlacierIr,
		ServerSideEncryption:      types.ServerSideEncryptionAwsKms,
		SSEKMSKeyId:               aws.String("arn:aws:kms:key/1"),
		ContentType:               aws.String("text/plain"),
		CacheControl:              aws.String("max-age=60"),
		PartsCount:                aws.Int32(3),
		ObjectLockRetainUntilDate: aws.Time(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)),
		Metadata:                  map[string]string{"owner": "ops", "build": "42"},
	}
	got := map[string]string{}
	var titles []string
	for _, s := range objectDetails(where, "docs/a.txt", out) {
		titles = append(titles, s.Title)
		for _, r := range s.Rows {
			got[r.Label] = r.Value
		}
	}
	if strings.Join(titles, ",") != "Object,Storage,HTTP headers,User metadata" {
		t.Fatalf("sections = %v", titles)
	}
	want := map[string]string{
		"Bucket": "bucket", "Key": "docs/a.txt", "Version": "v-1", "ETag": "abc123",
		"Storage class": "GLACIER_IR", "Encryption": "aws:kms (arn:aws:kms:key/1)",
		"Uploaded in": "3 parts", "Retain until": "2030-01-02T03:04:05Z",
		"Content-Type": "text/plain", "Cache-Control": "max-age=60",
		"x-amz-meta-build": "42", "x-amz-meta-owner": "ops",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if _, ok := got["Content-Encoding"]; ok {
		t.Error("an unset header must not be listed")
	}
}

func TestObjectDetailsDefaultToTheStandardClass(t *testing.T) {
	sections := objectDetails(nil, "a", &awss3.HeadObjectOutput{})
	if sections[1].Title != "Storage" || sections[1].Rows[0].Value != "STANDARD" {
		t.Fatalf("sections = %+v", sections)
	}
}

func TestALinkOnlyDownloads(t *testing.T) {
	c, _ := newFakeClient(t, listObjectsPage)
	sess := &Session{fs: c}
	for _, method := range []string{"put", "upload", "PUT"} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{}, sess, map[string]string{"path": "/a.txt"}, url.Values{"method": {method}}, nil)
		if _, err := presignObject(rc); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("method %q: err = %v, want ErrInvalidInput", method, err)
		}
	}
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, sess, map[string]string{"path": "/a.txt", "expiry": "600"}, nil, nil)
	res, err := presignObject(rc)
	if err != nil {
		t.Fatalf("presign: %v", err)
	}
	m := res.(map[string]any)
	if m["method"] != "GET" || m["expiresIn"] != 600 || !strings.Contains(m["url"].(string), "X-Amz-Expires=600") {
		t.Fatalf("result = %v", m)
	}
	if rc.AuditDetails()["expiry"] != "600" {
		t.Fatalf("audit = %v", rc.AuditDetails())
	}
}
