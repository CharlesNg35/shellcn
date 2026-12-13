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

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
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

func clientFor(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	api := awss3.New(awss3.Options{
		Region:       "us-east-1",
		Credentials:  credentials.NewStaticCredentialsProvider("id", "secret", ""),
		BaseEndpoint: aws.String(srv.URL),
		UsePathStyle: true,
	})
	return &Client{s3: api, uploader: transfermanager.New(api), bucket: "bucket"}
}

func TestWriteNewRefusesAnExistingKey(t *testing.T) {
	fake := &conditionalS3{objects: map[string]string{"/bucket/taken.txt": "theirs"}}
	c := clientFor(t, fake)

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

// unconditionalS3 rejects If-None-Match outright, as some S3-compatible
// endpoints do, and otherwise stores objects.
type unconditionalS3 struct {
	mu      sync.Mutex
	objects map[string]string
}

func (s *unconditionalS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == http.MethodPut && r.Header.Get("If-None-Match") != "":
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotImplemented)
		_, _ = w.Write([]byte(`<Error><Code>NotImplemented</Code><Message>A header you provided implies functionality that is not implemented</Message></Error>`))
	case r.Method == http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		s.objects[r.URL.Path] = string(body)
	case r.Method == http.MethodHead:
		if _, ok := s.objects[r.URL.Path]; !ok {
			w.WriteHeader(http.StatusNotFound)
		}
	default:
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ListBucketResult><Name>bucket</Name><KeyCount>0</KeyCount><IsTruncated>false</IsTruncated></ListBucketResult>`))
	}
}

func TestAnEndpointWithoutConditionalCreateFallsBackToACheckedOne(t *testing.T) {
	fake := &unconditionalS3{objects: map[string]string{"/bucket/taken.txt": "theirs"}}
	c := clientFor(t, fake)
	ctx := context.Background()

	err := c.WriteNew(ctx, "/free.txt", strings.NewReader("mine"))
	if !errors.Is(err, filesystem.ErrCreateNotExclusive) || c.CreatesExclusively() {
		t.Fatalf("a rejected condition must be reported and remembered: %v", err)
	}
	if _, ok := fake.objects["/bucket/free.txt"]; ok {
		t.Fatal("nothing is stored when the condition is rejected")
	}
	if err := c.WriteNew(ctx, "/free.txt", strings.NewReader("mine")); err != nil || fake.objects["/bucket/free.txt"] != "mine" {
		t.Fatalf("the retry should be a plain write: %v", err)
	}
	if err := c.WriteNew(ctx, "/taken.txt", strings.NewReader("mine")); !errors.Is(err, os.ErrExist) || fake.objects["/bucket/taken.txt"] != "theirs" {
		t.Fatalf("the checked write must still refuse a taken key: %v", err)
	}
}
