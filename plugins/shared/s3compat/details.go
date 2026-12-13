package s3compat

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

// Details lists what an object-storage browser's Info panel shows: where the
// object lives, how it is stored and encrypted, its HTTP headers and its user
// metadata. A folder is a key prefix and only reports where it is.
func (c *Client) Details(ctx context.Context, p string) ([]filesystem.DetailSection, error) {
	key := c.key(p)
	var where filesystem.Rows
	where.Add("Bucket", c.bucket)
	if key == c.prefix || strings.HasSuffix(p, "/") {
		where.Mono("Prefix", strings.TrimSuffix(key, "/")+"/")
		return where.Section("Object"), nil
	}
	out, err := c.s3.HeadObject(ctx, &awss3.HeadObjectInput{Bucket: aws.String(c.bucket), Key: aws.String(key)})
	if isNotFound(err) {
		where.Mono("Prefix", strings.TrimSuffix(key, "/")+"/")
		return where.Section("Object"), nil
	}
	if err != nil {
		return nil, err
	}
	return objectDetails(where, key, out), nil
}

func objectDetails(where filesystem.Rows, key string, out *awss3.HeadObjectOutput) []filesystem.DetailSection {
	where.Mono("Key", key)
	where.Mono("Version", aws.ToString(out.VersionId))
	where.Mono("ETag", strings.Trim(aws.ToString(out.ETag), `"`))

	var storage filesystem.Rows
	class := string(out.StorageClass)
	if class == "" {
		class = "STANDARD"
	}
	storage.Add("Storage class", class)
	storage.Add("Restore", aws.ToString(out.Restore))
	storage.Add("Archive status", string(out.ArchiveStatus))
	storage.Add("Encryption", encryption(out))
	if out.BucketKeyEnabled != nil && *out.BucketKeyEnabled {
		storage.Add("Bucket key", "Enabled")
	}
	storage.Add("Object lock", string(out.ObjectLockMode))
	if out.ObjectLockRetainUntilDate != nil {
		storage.Time("Retain until", *out.ObjectLockRetainUntilDate)
	}
	storage.Add("Legal hold", string(out.ObjectLockLegalHoldStatus))
	storage.Add("Replication", string(out.ReplicationStatus))
	if n := aws.ToInt32(out.PartsCount); n > 1 {
		storage.Add("Uploaded in", fmt.Sprintf("%d parts", n))
	}

	var headers filesystem.Rows
	headers.Add("Content-Type", aws.ToString(out.ContentType))
	headers.Add("Content-Encoding", aws.ToString(out.ContentEncoding))
	headers.Add("Content-Language", aws.ToString(out.ContentLanguage))
	headers.Add("Content-Disposition", aws.ToString(out.ContentDisposition))
	headers.Add("Cache-Control", aws.ToString(out.CacheControl))
	headers.Add("Expires", aws.ToString(out.ExpiresString))
	headers.Mono("Website redirect", aws.ToString(out.WebsiteRedirectLocation))

	var meta filesystem.Rows
	keys := make([]string, 0, len(out.Metadata))
	for k := range out.Metadata {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		meta.Add("x-amz-meta-"+k, out.Metadata[k])
	}

	sections := where.Section("Object")
	sections = append(sections, storage.Section("Storage")...)
	sections = append(sections, headers.Section("HTTP headers")...)
	return append(sections, meta.Section("User metadata")...)
}

func encryption(out *awss3.HeadObjectOutput) string {
	switch {
	case out.ServerSideEncryption == "":
		if out.SSECustomerAlgorithm != nil {
			return "SSE-C (" + aws.ToString(out.SSECustomerAlgorithm) + ")"
		}
		return ""
	case aws.ToString(out.SSEKMSKeyId) != "":
		return string(out.ServerSideEncryption) + " (" + aws.ToString(out.SSEKMSKeyId) + ")"
	default:
		return string(out.ServerSideEncryption)
	}
}
