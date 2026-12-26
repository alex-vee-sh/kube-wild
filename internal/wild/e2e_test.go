//go:build e2e

package wild

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The end-to-end test runs the built plugin with a real kubectl on the current cluster:
//
//	go test -tags e2e -run E2E ./internal/wild
//
// It creates the namespaces wild-e2e-a and wild-e2e-b, and deletes them at the end.

func kubectl(t *testing.T, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.Command(kubectlBin(), args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestE2E(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "kubectl-wild")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/kubectl-wild").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	t.Cleanup(func() {
		_ = exec.Command(kubectlBin(), "delete", "ns", "wild-e2e-a", "wild-e2e-b", "--ignore-not-found", "--wait=false").Run()
	})

	// The node selector matches no node, so the pods stay Pending
	var manifest strings.Builder
	for _, ns := range []string{"wild-e2e-a", "wild-e2e-b"} {
		manifest.WriteString("---\n{apiVersion: v1, kind: Namespace, metadata: {name: " + ns + "}}\n")
		for _, app := range []string{"web", "api", "api-canary"} {
			manifest.WriteString("---\n{apiVersion: v1, kind: Pod, metadata: {name: " + app + "-1, namespace: " + ns +
				", labels: {app: " + app + "}}, spec: {automountServiceAccountToken: false, nodeSelector: {wild-e2e: none}, " +
				"containers: [{name: c, image: registry.k8s.io/pause}]}}\n")
		}
	}
	kubectl(t, manifest.String(), "apply", "--server-side", "-f", "-")

	context := strings.TrimSpace(kubectl(t, "", "config", "current-context"))
	const all = "api-1 api-canary-1 web-1"
	const known = all + " wild-e2e-a wild-e2e-b"
	tests := []struct {
		args string
		want string // expected names, in order
		fail bool
	}{
		{args: "get po -n wild-e2e-a -o name", want: all},
		{args: "get pods web -n wild-e2e-a -o wide --no-headers", want: "web-1"},
		{args: "get pods -nwild-e2e-a -l app=api -oname", want: "api-1"},
		{args: "get pods web -n wild-e2e-a -o name --context " + context, want: "web-1"},
		{args: "get po -n wild-e2e-a --pod-status Running -o name", want: ""},
		{args: "get po -n wild-e2e-a --regex --unhealthy -o name", want: all},
		{args: "get pods -A --regex wild-e2e -o name", want: ""},
		{args: "get pods -A --regex ^api- --exclude ^api-canary --ns wild-e2e-b --no-headers", want: "wild-e2e-b api-1"},
		{args: "get pods -A wild-e2e-b/web-* -o name", want: "web-1"},
		{args: "get ns wild-e2e -A -o name", want: "wild-e2e-a wild-e2e-b"},
		{args: "delete deploy -n wild-e2e-a --unhealthy -y", fail: true},
		{args: "delete pods web -n wild-e2e-a --all -y", fail: true},
		{args: "delete po api-canary -n wild-e2e-a -y --force --grace-period 0", want: "api-canary-1 wild-e2e-a"},
		{args: "get pods -n wild-e2e-a -o name", want: "api-1 web-1"},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			cmd := exec.Command(bin, strings.Fields(tt.args)...)
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v, want failure %v\n%s", err, tt.fail, out)
			}
			var got []string
			for _, field := range strings.Fields(string(out)) {
				name := strings.Trim(field[strings.Index(field, "/")+1:], `"`)
				if strings.Contains(" "+known+" ", " "+name+" ") {
					got = append(got, name)
				}
			}
			if strings.Join(got, " ") != tt.want {
				t.Errorf("names = %v, want %q\n%s", got, tt.want, out)
			}
		})
	}
}
