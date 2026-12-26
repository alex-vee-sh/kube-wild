package main

import (
	"fmt"
	"strings"
)

// flagTarget says which kubectl calls a passthrough flag belongs to.
type flagTarget int

const (
	// targetFinal flags shape the output or the action, so only the final call gets them.
	targetFinal flagTarget = iota
	// targetSelect flags narrow the discovery list. kubectl rejects them next to resource
	// names, so the final call must not get them.
	targetSelect
	// targetConnection flags choose the cluster or user, so every kubectl call gets them.
	targetConnection
	// targetRejected flags choose objects on their own and would bypass the matched set.
	targetRejected
)

type kubectlFlag struct {
	target flagTarget
	// takesValue is true if the flag consumes the next argument when it has no "=".
	takesValue bool
}

var kubectlFlags = buildKubectlFlags()

func buildKubectlFlags() map[string]kubectlFlag {
	flags := map[string]kubectlFlag{}
	add := func(target flagTarget, takesValue bool, names string) {
		for _, name := range strings.Fields(names) {
			flags[name] = kubectlFlag{target: target, takesValue: takesValue}
		}
	}
	add(targetFinal, true, `-o --output -L --label-columns --sort-by --template --subresource --chunk-size
		--grace-period --timeout`)
	// --cascade takes a value only in the "--cascade=orphan" form.
	add(targetFinal, false, `--allow-missing-template-keys --cascade --containers --force -i --ignore-not-found
		--interactive --no-headers --now --output-watch-events --server-print --show-capacity --show-events
		--show-kind --show-labels --show-managed-fields --show-swap --sum --use-protocol-buffers --wait
		-w --watch --watch-only`)
	add(targetSelect, true, `-l --selector --field-selector`)
	add(targetConnection, true, `--as --as-group --as-uid --as-user-extra --cache-dir --certificate-authority
		--client-certificate --client-key --cluster --context --kubeconfig --kuberc --log-flush-frequency
		--password --profile --profile-output --proxy-url --request-timeout -s --server --tls-server-name
		--token --user --username -v --v --vmodule`)
	add(targetConnection, false, `--disable-compression --insecure-skip-tls-verify --match-server-version
		--warnings-as-errors`)
	add(targetRejected, true, `-f --filename -k --kustomize --raw`)
	add(targetRejected, false, `--all -R --recursive`)
	return flags
}

// pluginValueFlags are the plugin's own flags that take a value.
var pluginValueFlags = func() map[string]bool {
	set := map[string]bool{}
	for _, name := range strings.Fields(`--fuzzy-distance --prefix -p --preview --match --exclude --batch-size
		--ns --ns-prefix --ns-regex --confirm-threshold --older-than --younger-than --pod-status
		--label --label-prefix --label-contains --label-regex --label-key-regex
		--annotation --annotation-prefix --annotation-contains --annotation-regex --annotation-key-regex
		--node --node-prefix --node-regex --restarts --reason --container-name --group-by-label`) {
		set[name] = true
	}
	return set
}()

// expandFlag rewrites the compact spellings that kubectl accepts into the plain ones that
// parseArgs handles: "--ns=x" to "--ns x", "-nx" and "-n=x" to "-n x", "-Aw" to "-A -w".
// Arguments that need no rewriting are returned as they are.
func expandFlag(arg string) []string {
	if strings.HasPrefix(arg, "--") {
		name, value, hasValue := strings.Cut(arg, "=")
		if hasValue && (pluginValueFlags[name] || name == "--namespace") {
			return []string{name, value}
		}
		return []string{arg}
	}
	if !strings.HasPrefix(arg, "-") || len(arg) <= 2 || arg == "-unhealthy" {
		return []string{arg}
	}
	var out []string
	for rest := arg[1:]; rest != ""; rest = rest[1:] {
		short := "-" + rest[:1]
		if short == "-n" || pluginValueFlags[short] || kubectlFlags[short].takesValue {
			out = append(out, short)
			if value := strings.TrimPrefix(rest[1:], "="); value != "" {
				out = append(out, value)
			}
			return out
		}
		if _, known := kubectlFlags[short]; !known && short != "-A" && short != "-y" {
			return []string{arg} // not a group of short flags: report it as typed
		}
		out = append(out, short)
	}
	return out
}

// addKubectlFlag routes the kubectl flag at args[i] and returns how many arguments it used.
func (o *CLIOptions) addKubectlFlag(args []string, i int) (int, error) {
	name, _, hasValue := strings.Cut(args[i], "=")
	flag, known := kubectlFlags[name]
	if !known {
		return 0, fmt.Errorf("unknown flag: %s (to send it to the final kubectl command, put it after --)", args[i])
	}
	if flag.target == targetRejected {
		return 0, fmt.Errorf("%s is not supported: it selects resources without the pattern", name)
	}
	used := 1
	if flag.takesValue && !hasValue {
		if i+1 >= len(args) {
			return 0, fmt.Errorf("%s requires a value", name)
		}
		used = 2
	}
	tokens := args[i : i+used]
	switch flag.target {
	case targetConnection:
		o.ConnectionFlags = append(o.ConnectionFlags, tokens...)
	case targetSelect:
		o.DiscoveryFlags = append(o.DiscoveryFlags, tokens...)
	default:
		o.FinalFlags = append(o.FinalFlags, tokens...)
	}
	return used, nil
}

// connectionRunner adds the connection flags to every kubectl call, so that all of them
// reach the same cluster as the same user.
type connectionRunner struct {
	Runner
	flags []string
}

func (r connectionRunner) withFlags(args []string) []string {
	return append(append(make([]string, 0, len(r.flags)+len(args)), r.flags...), args...)
}

func (r connectionRunner) RunKubectl(args []string) error {
	return r.Runner.RunKubectl(r.withFlags(args))
}

func (r connectionRunner) CaptureKubectl(args []string) ([]byte, []byte, error) {
	return r.Runner.CaptureKubectl(r.withFlags(args))
}
