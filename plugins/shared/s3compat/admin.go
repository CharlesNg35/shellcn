package s3compat

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithy "github.com/aws/smithy-go"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	minPresignExpiry     = 1 * time.Second
	maxPresignExpiry     = 7 * 24 * time.Hour // S3 SigV4 presign hard limit
	defaultPresignExpiry = 15 * time.Minute
)

// bucketNameRe enforces the S3 bucket naming rules common to AWS and MinIO:
// 3-63 chars, lowercase letters/digits/hyphens/dots, starting and ending with a
// letter or digit. It deliberately rejects uppercase and underscores so a name
// is portable across both backends.
var bucketNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

func routeID(protocol, suffix string) string {
	return protocol + "." + suffix
}

// LinkRouteID names the route that signs a time-limited download link.
func LinkRouteID(protocol string) string { return routeID(protocol, "object.presign") }

func AWSRegionOptions() []plugin.Option {
	regions := []string{
		"us-east-1", "us-east-2", "us-west-1", "us-west-2",
		"af-south-1",
		"ap-east-1", "ap-east-2", "ap-northeast-1", "ap-northeast-2", "ap-northeast-3",
		"ap-south-1", "ap-south-2",
		"ap-southeast-1", "ap-southeast-2", "ap-southeast-3", "ap-southeast-4", "ap-southeast-5", "ap-southeast-6", "ap-southeast-7",
		"ca-central-1", "ca-west-1",
		"eu-central-1", "eu-central-2",
		"eu-north-1",
		"eu-south-1", "eu-south-2",
		"eu-west-1", "eu-west-2", "eu-west-3",
		"il-central-1",
		"me-central-1", "me-south-1",
		"mx-central-1",
		"sa-east-1",
		"us-gov-east-1", "us-gov-west-1",
	}
	options := make([]plugin.Option, 0, len(regions))
	for _, region := range regions {
		options = append(options, plugin.Option{Label: region, Value: region})
	}
	return options
}

// BucketTab is the bucket-administration tab: a table of buckets with create,
// delete, and versioning affordances. It coexists with the file browser tab so
// the object browser stays scoped to the connection's bucket while admins manage
// the account's buckets here.
func BucketTab(protocol string) plugin.Panel {
	return plugin.Panel{
		Key: "buckets", Label: "Buckets", Icon: plugin.Lucide("database"),
		Type:   plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: routeID(protocol, "buckets.list")},
		Config: plugin.TableConfig{
			Columns: bucketColumns(),
			ActionIDs: []string{
				routeID(protocol, "bucket.create"),
			},
			RowActionIDs: []string{
				routeID(protocol, "bucket.versions"),
				routeID(protocol, "bucket.versioning.set"),
				routeID(protocol, "bucket.delete"),
			},
			DefaultSort: &plugin.SortKey{Field: "createdAt", Desc: true},
			Exportable:  true,
			EmptyText:   "No buckets. Create one to start browsing objects.",
			RowClick:    plugin.RowClickDetail,
		},
	}
}

func bucketColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true},
		{Key: "region", Label: "Region", Sortable: true},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnDateTime, Sortable: true},
	}
}

func Actions(protocol string) []plugin.Action {
	return []plugin.Action{
		{ID: routeID(protocol, "bucket.create"), Label: "Create bucket", Icon: plugin.Lucide("plus"), RouteID: routeID(protocol, "bucket.create")},
		{ID: routeID(protocol, "bucket.versions"), Label: "Versions", Icon: plugin.Lucide("layers-3"), RouteID: routeID(protocol, "bucket.versions"), Params: bucketParams(), Open: plugin.OpenDialog, Panel: plugin.PanelTable, Config: bucketVersionsTableConfig()},
		{ID: routeID(protocol, "bucket.delete"), Label: "Delete", Icon: plugin.Lucide("trash-2"), RouteID: routeID(protocol, "bucket.delete"), Params: bucketParams(), Confirm: true, ConfirmText: "A bucket must be empty to be deleted.", Bulk: true, Noun: &plugin.Noun{One: "bucket", Other: "buckets"}},
		{ID: routeID(protocol, "bucket.versioning.set"), Label: "Edit versioning", Icon: plugin.Lucide("history"), RouteID: routeID(protocol, "bucket.versioning.set"), Params: bucketParams(), Confirm: true, ConfirmText: "Change bucket versioning? After versioning is enabled, S3 only allows suspending it."},
	}
}

func bucketVersionsTableConfig() plugin.TableConfig {
	return plugin.TableConfig{
		Columns: []plugin.Column{
			{Key: "key", Label: "Object key", Sortable: true},
			{Key: "versionId", Label: "Version ID", Sortable: true},
			{Key: "isLatest", Label: "Latest", Type: plugin.ColumnBool, Sortable: true},
			{Key: "deleteMarker", Label: "Delete marker", Type: plugin.ColumnBool, Sortable: true},
			{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true},
			{Key: "modTime", Label: "Modified", Type: plugin.ColumnDateTime, Sortable: true},
		},
		DefaultSort: &plugin.SortKey{Field: "modTime", Desc: true},
		Exportable:  true,
		EmptyText:   "No object versions found.",
		RowClick:    plugin.RowClickDetail,
	}
}

func bucketParams() map[string]string {
	return map[string]string{"bucket": "${record.name}"}
}

func AdminRoutes(protocol string) []plugin.Route {
	return []plugin.Route{
		{ID: routeID(protocol, "buckets.list"), Method: plugin.MethodGet, Path: "/buckets", Permission: protocol + ".buckets.read", Risk: plugin.RiskSafe, AuditEvent: routeID(protocol, "buckets.list"), Handle: listBuckets},
		{ID: routeID(protocol, "bucket.create"), Method: plugin.MethodPost, Path: "/buckets", Permission: protocol + ".buckets.write", Risk: plugin.RiskWrite, AuditEvent: routeID(protocol, "bucket.create"), Input: bucketCreateSchema(), Handle: createBucket},
		{ID: routeID(protocol, "bucket.delete"), Method: plugin.MethodDelete, Path: "/buckets/{bucket}", Permission: protocol + ".buckets.delete", Risk: plugin.RiskDestructive, AuditEvent: routeID(protocol, "bucket.delete"), Handle: deleteBucket},
		{ID: routeID(protocol, "bucket.versioning"), Method: plugin.MethodGet, Path: "/buckets/{bucket}/versioning", Permission: protocol + ".buckets.read", Risk: plugin.RiskSafe, AuditEvent: routeID(protocol, "bucket.versioning"), Handle: getVersioning},
		{ID: routeID(protocol, "bucket.versioning.set"), Method: plugin.MethodPut, Path: "/buckets/{bucket}/versioning", Permission: protocol + ".buckets.write", Risk: plugin.RiskWrite, AuditEvent: routeID(protocol, "bucket.versioning.set"), Input: versioningSchema(), Handle: setVersioning},
		{ID: routeID(protocol, "bucket.versions"), Method: plugin.MethodGet, Path: "/buckets/{bucket}/versions", Permission: protocol + ".buckets.read", Risk: plugin.RiskSafe, AuditEvent: routeID(protocol, "bucket.versions"), Handle: listVersions},
		// Privileged: a link keeps working for up to 7 days after the user's
		// access is revoked, and its downloads are not audited.
		{ID: routeID(protocol, "object.presign"), Method: plugin.MethodGet, Path: "/presign/{path}", Permission: protocol + ".files.read", Risk: plugin.RiskPrivileged, AuditEvent: routeID(protocol, "object.presign"), Handle: presignObject},
	}
}

func bucketCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Bucket", Fields: []plugin.Field{
		{Key: "name", Label: "Bucket name", Type: plugin.FieldText, Required: true, Placeholder: "my-bucket", Help: "Lowercase letters, numbers, dots and hyphens; 3-63 characters.", Validators: []plugin.Validator{
			{Type: plugin.ValidatorRegex, Value: `^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`, Message: "Use 3-63 lowercase letters, numbers, dots, or hyphens, starting and ending with a letter or number."},
		}},
		{Key: "region", Label: "Region", Type: plugin.FieldAutocomplete, Required: true, Default: "us-east-1", Placeholder: "us-east-1", Help: "AWS requires a region for bucket creation; us-east-1 uses the default location constraint.", Options: AWSRegionOptions()},
	}}}}
}

func versioningSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Versioning", Fields: []plugin.Field{
		{Key: "status", Label: "Versioning", Type: plugin.FieldSelect, Required: true, Options: []plugin.Option{
			{Label: "Enabled", Value: string(types.BucketVersioningStatusEnabled)},
			{Label: "Suspended", Value: string(types.BucketVersioningStatusSuspended)},
		}},
	}}}}
}

type bucketEntry struct {
	Name      string    `json:"name"`
	Region    string    `json:"region,omitempty"`
	CreatedAt time.Time `json:"createdAt,omitzero"`
}

type versioningState struct {
	Status string `json:"status"`
}

type objectVersionEntry struct {
	Key          string    `json:"key"`
	VersionID    string    `json:"versionId"`
	IsLatest     bool      `json:"isLatest"`
	DeleteMarker bool      `json:"deleteMarker,omitempty"`
	Size         int64     `json:"size,omitempty"`
	ModTime      time.Time `json:"modTime,omitzero"`
}

func listBuckets(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	out, err := c.s3.ListBuckets(rc.Ctx, &awss3.ListBucketsInput{})
	if err != nil {
		return nil, mapAdminError(err)
	}
	items := make([]bucketEntry, 0, len(out.Buckets))
	for _, b := range out.Buckets {
		entry := bucketEntry{Name: aws.ToString(b.Name), Region: aws.ToString(b.BucketRegion)}
		if b.CreationDate != nil {
			entry.CreatedAt = *b.CreationDate
		}
		items = append(items, entry)
	}
	return plugin.Page[bucketEntry]{Items: items}, nil
}

type bucketCreateRequest struct {
	Name   string `json:"name" validate:"required"`
	Region string `json:"region"`
}

func createBucket(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	var req bucketCreateRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := validateBucketName(req.Name)
	if err != nil {
		return nil, err
	}
	region := strings.TrimSpace(req.Region)
	if region == "" {
		region = c.region
	}
	_, err = c.s3.CreateBucket(rc.Ctx, createBucketInput(name, region))
	if err != nil {
		return nil, mapAdminError(err)
	}
	return bucketEntry{Name: name, Region: region}, nil
}

// createBucketInput builds the CreateBucket request, attaching a location
// constraint for every region except us-east-1 (the API rejects an explicit
// constraint for the default region on AWS).
func createBucketInput(name, region string) *awss3.CreateBucketInput {
	in := &awss3.CreateBucketInput{Bucket: aws.String(name)}
	if region != "" && region != "us-east-1" {
		in.CreateBucketConfiguration = &types.CreateBucketConfiguration{
			LocationConstraint: types.BucketLocationConstraint(region),
		}
	}
	return in
}

func deleteBucket(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	name, err := validateBucketName(rc.Param("bucket"))
	if err != nil {
		return nil, err
	}
	_, err = c.s3.DeleteBucket(rc.Ctx, &awss3.DeleteBucketInput{Bucket: aws.String(name)})
	if err != nil {
		return nil, mapAdminError(err)
	}
	return map[string]bool{"ok": true}, nil
}

func getVersioning(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	name, err := validateBucketName(rc.Param("bucket"))
	if err != nil {
		return nil, err
	}
	out, err := c.s3.GetBucketVersioning(rc.Ctx, &awss3.GetBucketVersioningInput{Bucket: aws.String(name)})
	if err != nil {
		return nil, mapAdminError(err)
	}
	status := string(out.Status)
	if status == "" {
		status = "Disabled"
	}
	return versioningState{Status: status}, nil
}

type versioningRequest struct {
	Status string `json:"status" validate:"required"`
}

func setVersioning(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	name, err := validateBucketName(rc.Param("bucket"))
	if err != nil {
		return nil, err
	}
	var req versioningRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	status, err := validateVersioningStatus(req.Status)
	if err != nil {
		return nil, err
	}
	_, err = c.s3.PutBucketVersioning(rc.Ctx, &awss3.PutBucketVersioningInput{
		Bucket:                  aws.String(name),
		VersioningConfiguration: &types.VersioningConfiguration{Status: status},
	})
	if err != nil {
		return nil, mapAdminError(err)
	}
	return versioningState{Status: string(status)}, nil
}

func listVersions(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	name, err := validateBucketName(rc.Param("bucket"))
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = plugin.DefaultPageLimit
	}
	if limit > plugin.MaxPageLimit {
		limit = plugin.MaxPageLimit
	}
	in := &awss3.ListObjectVersionsInput{Bucket: aws.String(name), MaxKeys: aws.Int32(int32(limit))}
	if prefix := strings.TrimSpace(rc.Query().Get("prefix")); prefix != "" {
		in.Prefix = aws.String(prefix)
	}
	if key, version := decodeVersionCursor(req.Cursor); key != "" || version != "" {
		in.KeyMarker = aws.String(key)
		if version != "" {
			in.VersionIdMarker = aws.String(version)
		}
	}
	out, err := c.s3.ListObjectVersions(rc.Ctx, in)
	if err != nil {
		return nil, mapAdminError(err)
	}
	page := plugin.Page[objectVersionEntry]{Items: versionEntries(out)}
	if aws.ToBool(out.IsTruncated) {
		page.NextCursor = encodeVersionCursor(aws.ToString(out.NextKeyMarker), aws.ToString(out.NextVersionIdMarker))
	}
	return page, nil
}

// versionEntries flattens one ListObjectVersions page: a version listing
// interleaves live versions and delete markers, and both belong in the table.
func versionEntries(out *awss3.ListObjectVersionsOutput) []objectVersionEntry {
	items := make([]objectVersionEntry, 0, len(out.Versions)+len(out.DeleteMarkers))
	for _, v := range out.Versions {
		entry := objectVersionEntry{
			Key:       aws.ToString(v.Key),
			VersionID: aws.ToString(v.VersionId),
			IsLatest:  aws.ToBool(v.IsLatest),
			Size:      aws.ToInt64(v.Size),
		}
		if v.LastModified != nil {
			entry.ModTime = *v.LastModified
		}
		items = append(items, entry)
	}
	for _, m := range out.DeleteMarkers {
		entry := objectVersionEntry{
			Key:          aws.ToString(m.Key),
			VersionID:    aws.ToString(m.VersionId),
			IsLatest:     aws.ToBool(m.IsLatest),
			DeleteMarker: true,
		}
		if m.LastModified != nil {
			entry.ModTime = *m.LastModified
		}
		items = append(items, entry)
	}
	return items
}

// versionCursor carries the key/version markers S3 pages object versions with.
type versionCursor struct {
	Key       string `json:"k,omitempty"`
	VersionID string `json:"v,omitempty"`
}

func encodeVersionCursor(key, versionID string) string {
	if key == "" && versionID == "" {
		return ""
	}
	raw, err := json.Marshal(versionCursor{Key: key, VersionID: versionID})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeVersionCursor(cursor string) (string, string) {
	if cursor == "" {
		return "", ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", ""
	}
	var c versionCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", ""
	}
	return c.Key, c.VersionID
}

func presignObject(rc *plugin.RequestContext) (any, error) {
	c, err := adminClient(rc)
	if err != nil {
		return nil, err
	}
	key, err := presignKey(c, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	expiry, err := parseExpiry(paramOrQuery(rc, "expiry"))
	if err != nil {
		return nil, err
	}
	// A link only reads: an upload link would grant writes on a route
	// that needs only the read permission, and outside the audit log.
	if m := strings.ToLower(strings.TrimSpace(paramOrQuery(rc, "method"))); m != "" && m != "get" && m != "download" {
		return nil, fmt.Errorf("%w: links can only download", plugin.ErrInvalidInput)
	}
	req, err := c.presign.PresignGetObject(rc.Ctx, &awss3.GetObjectInput{Bucket: aws.String(c.bucket), Key: aws.String(key)}, awss3.WithPresignExpires(expiry))
	if err != nil {
		return nil, mapAdminError(err)
	}
	rc.AuditDetail("expiry", strconv.Itoa(int(expiry.Seconds())))
	return presignResult(req.URL, "GET", expiry), nil
}

// paramOrQuery reads a renderer param (p.name) or a plain query value.
func paramOrQuery(rc *plugin.RequestContext, name string) string {
	if v := rc.Param(name); v != "" {
		return v
	}
	return rc.Query().Get(name)
}

func presignResult(url, method string, expiry time.Duration) map[string]any {
	return map[string]any{
		"url":       url,
		"method":    method,
		"expiresIn": int(expiry.Seconds()),
	}
}

// adminClient unwraps the request's session to the bucket-scoped client.
func adminClient(rc *plugin.RequestContext) (*Client, error) {
	s, err := plugin.SessionAs[*Session](rc.Session, fmt.Errorf("%w: object store session unavailable", plugin.ErrUnavailable))
	if err != nil {
		return nil, err
	}
	return s.fs, nil
}

func validateBucketName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("%w: bucket is required", plugin.ErrInvalidInput)
	}
	if !bucketNameRe.MatchString(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("%w: invalid bucket name", plugin.ErrInvalidInput)
	}
	return name, nil
}

func validateVersioningStatus(raw string) (types.BucketVersioningStatus, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "enabled":
		return types.BucketVersioningStatusEnabled, nil
	case "suspended":
		return types.BucketVersioningStatusSuspended, nil
	default:
		return "", fmt.Errorf("%w: versioning status must be Enabled or Suspended", plugin.ErrInvalidInput)
	}
}

// parseExpiry reads a presign expiry in seconds, applying the default when blank
// and clamping to the SigV4-allowed window.
func parseExpiry(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultPresignExpiry, nil
	}
	secs, err := strconv.Atoi(raw)
	if err != nil || secs <= 0 {
		return 0, fmt.Errorf("%w: expiry must be a positive number of seconds", plugin.ErrInvalidInput)
	}
	d := time.Duration(secs) * time.Second
	if d < minPresignExpiry {
		d = minPresignExpiry
	}
	if d > maxPresignExpiry {
		d = maxPresignExpiry
	}
	return d, nil
}

// presignKey resolves a browser path to the bucket-scoped object key, rejecting
// empty or directory paths (a presigned URL targets a single object).
func presignKey(c *Client, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "." || raw == "/" || strings.HasSuffix(raw, "/") || strings.ContainsRune(raw, 0) {
		return "", fmt.Errorf("%w: object path is required", plugin.ErrInvalidInput)
	}
	key := c.key(raw)
	if key == "" || strings.HasSuffix(key, "/") {
		return "", fmt.Errorf("%w: object path is required", plugin.ErrInvalidInput)
	}
	return key, nil
}

func mapAdminError(err error) error {
	if err == nil {
		return nil
	}
	if isNotFound(err) {
		return fmt.Errorf("%w: %v", plugin.ErrNotFound, err)
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch":
			return fmt.Errorf("%w: %s", plugin.ErrForbidden, apiErr.ErrorMessage())
		case "BucketAlreadyExists", "BucketAlreadyOwnedByYou", "BucketNotEmpty":
			return fmt.Errorf("%w: %s", plugin.ErrConflict, apiErr.ErrorMessage())
		case "InvalidBucketName", "InvalidArgument":
			return fmt.Errorf("%w: %s", plugin.ErrInvalidInput, apiErr.ErrorMessage())
		}
	}
	return fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
}
