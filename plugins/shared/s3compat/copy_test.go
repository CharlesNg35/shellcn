package s3compat

import "testing"

func TestCopySourceKeepsTheBucketKeySeparators(t *testing.T) {
	for _, tc := range []struct{ bucket, key, want string }{
		{"live-bucket", "notes.txt", "live-bucket/notes.txt"},
		{"live-bucket", "dir/sub/notes.txt", "live-bucket/dir/sub/notes.txt"},
		{"b", "with space/ünï 🚀.txt", "b/with%20space/%C3%BCn%C3%AF%20%F0%9F%9A%80.txt"},
		{"b", "a?b#c%d", "b/a%3Fb%23c%25d"},
	} {
		if got := copySource(tc.bucket, tc.key); got != tc.want {
			t.Fatalf("copySource(%q, %q) = %q, want %q", tc.bucket, tc.key, got, tc.want)
		}
	}
}
