package main

import (
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

const podListJSON = `{"items":[
 {"metadata":{"name":"api-1","namespace":"api-prod"},"status":{"phase":"Running","containerStatuses":[{"name":"c","ready":true,"state":{"running":{}}}]}},
 {"metadata":{"name":"api-canary-1","namespace":"api-prod"},"status":{"phase":"Running","containerStatuses":[{"name":"c","ready":false,"restartCount":4,"state":{"waiting":{"reason":"CrashLoopBackOff"}}}]}},
 {"metadata":{"name":"db-0","namespace":"api-prod"},"status":{"phase":"Running","containerStatuses":[{"name":"c","ready":true,"state":{"running":{}}}]}}
]}`

// listRunner answers every "get -o json" with the same pods, whatever the other flags are.
type listRunner struct{ fakeRunner }

func (l *listRunner) CaptureKubectl(args []string) ([]byte, []byte, error) {
	l.calls = append(l.calls, args)
	if strings.Contains(strings.Join(args, " "), "-o json") {
		return []byte(podListJSON), nil, nil
	}
	return []byte("pods\n"), nil, nil
}

// runCLI parses and runs a command line, and returns what it printed and the kubectl calls.
func runCLI(t *testing.T, args ...string) (string, [][]string, error) {
	t.Helper()
	clearResourceCaches()
	opts, err := parseArgs(args)
	if err != nil {
		return "", nil, err
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	runner := &listRunner{}
	runErr := runCommand(runner, opts)
	os.Stdout = stdout
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out), runner.calls, runErr
}

func TestDeleteSelection(t *testing.T) {
	tests := []struct {
		name string
		args string
		want string // names after the dry-run prefix; empty means nothing matched
	}{
		{"unhealthy pods", "pods --unhealthy", "api-canary-1"},
		{"unhealthy po", "po --unhealthy", "api-canary-1"},
		{"unhealthy pod", "pod --unhealthy", "api-canary-1"},
		{"status po", "po --pod-status CrashLoopBackOff", "api-canary-1"},
		{"restarts po", "po --restarts >3", "api-canary-1"},
		{"not ready po", "po --containers-not-ready", "api-canary-1"},
		{"reason po", "po --reason CrashLoopBackOff", "api-canary-1"},
		{"exclude holds with -A", "pods -A --regex api- --exclude ^api-canary", "api-prod/api-1"},
		{"contains ignores namespace", "pods -A --contains api-prod", ""},
		{"regex ignores namespace", "pods -A --regex ^api-", "api-prod/api-1, api-prod/api-canary-1"},
		{"slash matches namespace", "pods -A api-prod/db-*", "api-prod/db-0"},
		{"slash in exclude", "pods -A --exclude api-prod/api-*", "api-prod/db-0"},
		{"regex without pattern", "pods --regex --unhealthy", "api-canary-1"},
		{"contains without pattern", "pods --contains --unhealthy", "api-canary-1"},
		{"fuzzy without pattern", "pods --fuzzy --unhealthy", "api-canary-1"},
		{"regex prefix is literal", "pods --regex -p db", "db-0"},
		{"equals form", "pods --exclude=api-*", "db-0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := runCLI(t, append([]string{"delete"}, strings.Fields(tt.args+" --dry-run")...)...)
			if err != nil {
				t.Fatal(err)
			}
			_, got, _ := strings.Cut(strings.TrimSpace(out), ": ")
			if got != tt.want {
				t.Errorf("selected %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRejectedCommands(t *testing.T) {
	for _, args := range []string{
		"delete deployments --unhealthy -y",
		"delete pods,svc --restarts >3 -y",
		"delete pods api --all -y",
		"delete pods api -f x.yaml -y",
		"delete pods api -Rf x.yaml -y",
		"delete pods --unhealty -y",
		"get pods -o",
		"get pods --contains -p api",
	} {
		_, calls, err := runCLI(t, strings.Fields(args)...)
		if err == nil {
			t.Errorf("%s: expected an error", args)
		}
		if len(calls) != 0 {
			t.Errorf("%s: kubectl was called: %v", args, calls)
		}
	}
}

func TestFlagRouting(t *testing.T) {
	const discovery = "get pods -o json"
	tests := []struct{ args, list, final string }{
		{"get pods db -o wide", discovery, "get pods db-0 -o wide"},
		{"get pods db -owide", discovery, "get pods db-0 -o wide"},
		{"get pods db -o=wide", discovery, "get pods db-0 -o wide"},
		{"get pods db --output=wide", discovery, "get pods db-0 --output=wide"},
		{"get pods -o wide db", discovery, "get pods db-0 -o wide"},
		{"get pods db -l app=web", discovery + " -l app=web", "get pods db-0"},
		{"get pods db -napi-prod -w", discovery + " -n api-prod", "get pods db-0 -n api-prod -w"},
		{"get pods db --context c", "--context c " + discovery, "--context c get pods db-0"},
		{"delete pods db -y --force --grace-period 0", discovery, "delete pods db-0 --force --grace-period 0"},
		{"delete pods db -y --dry-run=server", discovery, "delete pods db-0 --dry-run=server"},
	}
	for _, tt := range tests {
		t.Run(tt.args, func(t *testing.T) {
			_, calls, err := runCLI(t, strings.Fields(tt.args)...)
			if err != nil {
				t.Fatal(err)
			}
			got := []string{strings.Join(calls[len(calls)-2], " "), strings.Join(calls[len(calls)-1], " ")}
			if want := []string{tt.list, tt.final}; !reflect.DeepEqual(got, want) {
				t.Errorf("calls = %q, want %q", got, want)
			}
		})
	}
}

func TestDeletePreviewOmitsDeleteFlags(t *testing.T) {
	opts, err := parseArgs([]string{"delete", "pods", "db", "-A", "--force"})
	if err != nil {
		t.Fatal(err)
	}
	clearResourceCaches()
	runner := &listRunner{}
	if err := previewAsTable(runner, opts, []matchedRef{{ns: "api-prod", name: "db-0"}}); err != nil {
		t.Fatal(err)
	}
	for _, call := range runner.calls {
		if containsFlag(call, "--force") {
			t.Errorf("preview passed a delete flag: %v", call)
		}
	}
}
