package s3compat

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
)

// conditionalS3 stores PUT bodies and answers 412 to If-None-Match: * on a
// key that exists, as S3 does.
type conditionalS3 struct {
	mu      sync.Mutex
	objects map[string]string
	headers []string
}

func (s *conditionalS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	s.headers = append(s.headers, r.Header.Get("If-None-Match"))
	if _, ok := s.objects[r.URL.Path]; ok && r.Header.Get("If-None-Match") == "*" {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = w.Write([]byte(`<Error><Code>PreconditionFailed</Code><Message>At least one of the pre-conditions you specified did not hold</Message></Error>`))
		return
	}
	body, _ := io.ReadAll(r.Body)
	s.objects[r.URL.Path] = string(body)
}

func TestWriteNewRefusesAnExistingKey(t *testing.T) {
	fake := &conditionalS3{objects: map[string]string{"/bucket/taken.txt": "theirs"}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	api := awss3.New(awss3.Options{
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider("id", "secret", ""),
		BaseEndpoint: aws.String(srv.URL),
		UsePathStyle: true,
	})
	c := &Client{s3: api, uploader: transfermanager.New(api), bucket: "bucket"}

	err := c.WriteNew(context.Background(), "/taken.txt", strings.NewReader("mine"))
	if !errors.Is(err, os.ErrExist) || fake.objects["/bucket/taken.txt"] != "theirs" {
		t.Fatalf("err = %v, object = %q", err, fake.objects["/bucket/taken.txt"])
	}
	if err := c.WriteNew(context.Background(), "/free.txt", strings.NewReader("mine")); err != nil || fake.objects["/bucket/free.txt"] != "mine" {
		t.Fatalf("a free key should be created: %v", err)
	}
	for _, h := range fake.headers {
		if h != "*" {
			t.Fatalf("every exclusive PUT must carry If-None-Match: *, got %q", fake.headers)
		}
	}
}

type completions struct {
	transfermanager.S3APIClient
	got *awss3.CompleteMultipartUploadInput
}

func (c *completions) CompleteMultipartUpload(_ context.Context, in *awss3.CompleteMultipartUploadInput, _ ...func(*awss3.Options)) (*awss3.CompleteMultipartUploadOutput, error) {
	c.got = in
	return &awss3.CompleteMultipartUploadOutput{}, nil
}

func TestAMultipartCreateIsConditionalToo(t *testing.T) {
	rec := &completions{}
	_, _ = createOnly{rec}.CompleteMultipartUpload(context.Background(), &awss3.CompleteMultipartUploadInput{})
	if rec.got == nil || aws.ToString(rec.got.IfNoneMatch) != "*" {
		t.Fatal("the multipart completion must carry If-None-Match: *")
	}
}
