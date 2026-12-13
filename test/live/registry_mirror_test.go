package live_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const script = "registry-mirror.sh"

func run(t *testing.T, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("bash", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", script, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestBaseImagesSkipFlagsStagesScratchAndArgs(t *testing.T) {
	got := run(t, nil, "bases", "testdata/Dockerfile.multistage", "testdata/Dockerfile.single")
	// Stage names belong to their own file: "build" in the second file is an image.
	want := "alpine:3.20\nbuild\ndebian:bookworm-slim\ngolang:1.26-alpine"
	if got != want {
		t.Fatalf("bases:\n got %q\nwant %q", got, want)
	}
}

// stubs puts fake docker and curl first on PATH. docker logs its arguments
// and fails for mirror names when the mirror is down; curl answers the
// mirror's manifest probe.
func stubs(t *testing.T, mirrorUp bool) (env []string, calls func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "docker.log")
	status := "1"
	if mirrorUp {
		status = "0"
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("docker", `echo "$*" >> "`+log+`"
case "$*" in *mirror.gcr.io*) exit `+status+`;; esac
`)
	write("curl", "exit "+status+"\n")
	env = []string{"PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH"), "LIVE_REGISTRY_MIRROR=https://mirror.gcr.io"}
	return env, func() string {
		b, _ := os.ReadFile(log)
		return strings.TrimSpace(string(b))
	}
}

func TestPullLabelsWhereEachImageCameFrom(t *testing.T) {
	const digest = "atmoz/sftp:alpine@sha256:a4d5c4c5d7e43148f42ff049af68258f6b0a9dadacccd279bc6ef66de5ab680d"
	cases := []struct {
		name     string
		mirrorUp bool
		ref      string
		want     string
		pulls    string
	}{
		{"tag from the mirror", true, "rclone/rclone:1.76.1", "mirror hit: rclone/rclone:1.76.1 <- mirror.gcr.io/rclone/rclone:1.76.1", "pull --quiet mirror.gcr.io/rclone/rclone:1.76.1"},
		{"tag missing from the mirror", false, "alpine:3.20", "hub (fallback): alpine:3.20", "pull --quiet alpine:3.20"},
		{"digest the mirror holds", true, digest, "mirror (daemon): " + digest, "pull --quiet " + digest},
		{"digest missing from the mirror", false, digest, "hub (fallback): " + digest, "pull --quiet " + digest},
		{"another registry", true, "quay.io/podman/stable:v6.2.1", "registry: quay.io/podman/stable:v6.2.1", "pull --quiet quay.io/podman/stable:v6.2.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, calls := stubs(t, tc.mirrorUp)
			if got := run(t, env, "pull-one", tc.ref); got != tc.want {
				t.Fatalf("label:\n got %q\nwant %q", got, tc.want)
			}
			if got := calls(); !strings.Contains(got, tc.pulls) {
				t.Fatalf("docker calls %q lack %q", got, tc.pulls)
			}
		})
	}
}
