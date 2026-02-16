package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

// Pool for reusing K8sItemPartial structs during JSON parsing
var itemPool = sync.Pool{
	New: func() interface{} {
		return &K8sItemPartial{}
	},
}

type Runner interface {
	RunKubectl(args []string) error
	CaptureKubectl(args []string) (stdout []byte, stderr []byte, err error)
}

type ExecRunner struct{}

func kubectlBin() string {
	if b := os.Getenv("WILD_KUBECTL"); b != "" {
		return b
	}
	if b := os.Getenv("KUBECTL"); b != "" {
		return b
	}
	return "kubectl"
}

func (ExecRunner) RunKubectl(args []string) error {
	cmd := exec.Command(kubectlBin(), args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func (ExecRunner) CaptureKubectl(args []string) ([]byte, []byte, error) {
	cmd := exec.Command(kubectlBin(), args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.Bytes(), errBuf.Bytes(), err
}

// In-process caches (per run). Safe without locks for single-threaded CLI usage.
var resourceScopeCache = map[string]bool{}
var resourceCanonicalCache = map[string]string{}

// clearResourceCaches clears the resource caches (for testing)
func clearResourceCaches() {
	resourceScopeCache = map[string]bool{}
	resourceCanonicalCache = map[string]string{}
}

// isResourceNamespaced determines if a given resource name (e.g., "pods", "bgppeers" or
// "bgppeers.metallb.io") is namespaced by consulting `kubectl api-resources`.
// Returns true if namespaced, false if cluster-scoped. If detection fails, defaults to true.
func isResourceNamespaced(runner Runner, resource string) (bool, error) {
	if v, ok := resourceScopeCache[strings.ToLower(resource)]; ok {
		return v, nil
	}
	// Helper to check membership of resource in a list returned by api-resources -o name
	matches := func(list string, res string) bool {
		res = strings.ToLower(res)
		lines := strings.Split(strings.ToLower(list), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if line == res {
				return true
			}
			if strings.HasPrefix(line, res+".") {
				return true
			}
			if strings.HasSuffix(line, "."+res) {
				return true
			}
		}
		return false
	}
	// First, check namespaced=true
	out, _, err := runner.CaptureKubectl([]string{"api-resources", "-o", "name", "--verbs=list", "--namespaced=true"})
	if err == nil && matches(string(out), resource) {
		resourceScopeCache[strings.ToLower(resource)] = true
		return true, nil
	}
	// Then, check namespaced=false
	out2, _, err2 := runner.CaptureKubectl([]string{"api-resources", "-o", "name", "--verbs=list", "--namespaced=false"})
	if err2 == nil && matches(string(out2), resource) {
		resourceScopeCache[strings.ToLower(resource)] = false
		return false, nil
	}
	// Fallback: assume namespaced if undetermined
	if err != nil {
		resourceScopeCache[strings.ToLower(resource)] = true
		return true, err
	}
	if err2 != nil {
		resourceScopeCache[strings.ToLower(resource)] = true
		return true, err2
	}
	resourceScopeCache[strings.ToLower(resource)] = true
	return true, nil
}

// resolveCanonicalResource resolves user-provided resource tokens (shortname, singular, plural,
// or group-qualified) to canonical form as printed by `kubectl api-resources -o name`, e.g.,
// "bgppeers.metallb.io". If resolution fails, returns the input unchanged.
func resolveCanonicalResource(runner Runner, resource string) (string, error) {
	lower := strings.ToLower(resource)
	if v, ok := resourceCanonicalCache[lower]; ok {
		return v, nil
	}
	// If already contains a dot, verify via -o name list and accept as-is if present
	if strings.Contains(lower, ".") {
		if out, _, err := runner.CaptureKubectl([]string{"api-resources", "-o", "name", "--verbs=list"}); err == nil {
			lines := strings.Split(strings.ToLower(string(out)), "\n")
			for _, l := range lines {
				if strings.TrimSpace(l) == lower {
					resourceCanonicalCache[lower] = lower
					return lower, nil
				}
			}
		}
		// fall through to attempt table-based matching
	}
	// Build index from table: NAME, SHORTNAMES, APIGROUP, NAMESPACED, KIND, VERBS
	out, _, err := runner.CaptureKubectl([]string{"api-resources", "--verbs=list"})
	if err != nil {
		// best-effort: return unchanged
		resourceCanonicalCache[lower] = lower
		return lower, err
	}
	lines := strings.Split(string(out), "\n")
	// Skip until header line containing NAME and NAMESPACED
	start := 0
	for i, ln := range lines {
		if strings.Contains(ln, "NAME") && strings.Contains(ln, "NAMESPACED") {
			start = i + 1
			break
		}
	}
	type row struct {
		name, apigroup, kind string
		shorts               []string
	}
	var rows []row
	for i := start; i < len(lines); i++ {
		ln := strings.TrimSpace(lines[i])
		if ln == "" || strings.HasPrefix(ln, "NAME") {
			continue
		}
		fields := strings.Fields(ln)
		if len(fields) < 4 {
			continue
		}
		// Find index of namespaced token (true/false)
		idxNs := -1
		for j, f := range fields {
			if f == "true" || f == "false" {
				idxNs = j
				break
			}
		}
		if idxNs == -1 || idxNs+1 >= len(fields) {
			continue
		}
		name := fields[0]
		kind := fields[idxNs+1]
		apigroup := ""
		if idxNs-1 >= 1 {
			apigroup = fields[idxNs-1]
			// If apigroup looks like a shortnames CSV (no dot and not known true/false), we treat apigroup as actual group anyway; it's fine for CRDs where group present.
		}
		var shorts []string
		if idxNs-1 > 0 {
			shorts = fields[1 : idxNs-1]
		}
		rows = append(rows, row{name: strings.ToLower(name), apigroup: strings.ToLower(apigroup), kind: strings.ToLower(kind), shorts: toLowerSlice(shorts)})
	}
	// Collect all matching canonicals (same shortname/kind can exist in multiple API groups)
	var matches []string
	seen := map[string]bool{}
	add := func(c string) {
		if c != "" && !seen[c] {
			seen[c] = true
			matches = append(matches, c)
		}
	}
	for _, r := range rows {
		canonical := r.name
		if r.apigroup != "" && r.apigroup != "<none>" && r.apigroup != "core" {
			canonical = canonical + "." + r.apigroup
		}
		if lower == canonical || lower == r.name {
			add(canonical)
			continue
		}
		for _, s := range r.shorts {
			if lower == s {
				if r.apigroup == "" || r.apigroup == "<none>" || r.apigroup == "core" {
					add(lower) // core: keep shortname
				} else {
					add(canonical) // CRD: use canonical
				}
				break
			}
		}
		if lower == r.kind {
			add(canonical)
		}
	}
	if len(matches) == 0 {
		resourceCanonicalCache[lower] = lower
		return lower, nil
	}
	if len(matches) == 1 {
		resourceCanonicalCache[lower] = matches[0]
		return matches[0], nil
	}
	// Multiple API groups/resources match (e.g. same shortname in different groups): deterministic pick + warn
	sort.Strings(matches)
	chosen := matches[0]
	resourceCanonicalCache[lower] = chosen
	fmt.Fprintf(os.Stderr, "Warning: resource %q is ambiguous (%d matches: %s). Using %q. Specify full name (e.g. resource.group) to disambiguate.\n",
		resource, len(matches), strings.Join(matches, ", "), chosen)
	return chosen, nil
}

func toLowerSlice(ss []string) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		out = append(out, strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(s, ","), ",")))
	}
	return out
}

// K8sListPartial is a minimal subset for -o json parsing
type K8sListPartial struct {
	Items []struct {
		Metadata struct {
			Name              string            `json:"name"`
			Namespace         string            `json:"namespace"`
			CreationTimestamp string            `json:"creationTimestamp"`
			Labels            map[string]string `json:"labels"`
			Annotations       map[string]string `json:"annotations"`
			OwnerReferences   []struct {
				Kind string `json:"kind"`
				Name string `json:"name"`
			} `json:"ownerReferences"`
		} `json:"metadata"`
		Spec *struct {
			NodeName string `json:"nodeName"`
		} `json:"spec"`
		Status *struct {
			Phase             string `json:"phase"`
			ContainerStatuses []struct {
				Name         string `json:"name"`
				Ready        bool   `json:"ready"`
				RestartCount int    `json:"restartCount"`
				State        *struct {
					Waiting *struct {
						Reason string `json:"reason"`
					} `json:"waiting"`
					Terminated *struct {
						Reason string `json:"reason"`
					} `json:"terminated"`
					Running *struct{} `json:"running"`
				} `json:"state"`
			} `json:"containerStatuses"`
		} `json:"status"`
	} `json:"items"`
}

// K8sItemPartial is a single item for streaming JSON parsing
type K8sItemPartial struct {
	Metadata struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		CreationTimestamp string            `json:"creationTimestamp"`
		Labels            map[string]string `json:"labels"`
		Annotations       map[string]string `json:"annotations"`
		OwnerReferences   []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"ownerReferences"`
	} `json:"metadata"`
	Spec *struct {
		NodeName string `json:"nodeName"`
	} `json:"spec"`
	Status *struct {
		Phase             string `json:"phase"`
		ContainerStatuses []struct {
			Name         string `json:"name"`
			Ready        bool   `json:"ready"`
			RestartCount int    `json:"restartCount"`
			State        *struct {
				Waiting *struct {
					Reason string `json:"reason"`
				} `json:"waiting"`
				Terminated *struct {
					Reason string `json:"reason"`
				} `json:"terminated"`
				Running *struct{} `json:"running"`
			} `json:"state"`
		} `json:"containerStatuses"`
	} `json:"status"`
}

func discoverNames(runner Runner, resource string, discoveryFlags []string) ([]NameRef, error) {
	args := []string{"get", resource, "-o", "json"}
	// Filter out user-provided output flags and drop -A/-n for cluster-scoped resources
	filtered := filterOutputFlags(discoveryFlags)
	if namespaced, err := isResourceNamespaced(runner, resource); err == nil && !namespaced {
		filtered = stripAllNamespacesFlag(stripNamespaceFlag(filtered))
	}
	args = append(args, filtered...)
	out, errOut, err := runner.CaptureKubectl(args)
	if err != nil {
		if len(errOut) > 0 {
			return nil, errors.New(strings.TrimSpace(string(errOut)))
		}
		return nil, err
	}

	// Use streaming JSON decoder for better performance with large lists
	return parseK8sListStreaming(out)
}

// parseK8sListStreaming uses a streaming JSON decoder to parse items one at a time.
// This is more memory-efficient than json.Unmarshal for large lists because it
// doesn't need to hold the entire parsed structure in memory.
func parseK8sListStreaming(data []byte) ([]NameRef, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty response from kubectl")
	}

	// Fast path: find "items" position using byte scanning
	// This is faster than token-by-token parsing for the initial structure
	itemsStart := bytes.Index(data, []byte(`"items":`))
	if itemsStart == -1 {
		itemsStart = bytes.Index(data, []byte(`"items" :`))
	}
	if itemsStart == -1 {
		return nil, fmt.Errorf("no items array found in kubectl output")
	}

	// Find the [ after "items":
	arrayStart := bytes.IndexByte(data[itemsStart:], '[')
	if arrayStart == -1 {
		return nil, fmt.Errorf("no items array found in kubectl output")
	}
	arrayStart += itemsStart

	// Create decoder starting from the array
	dec := json.NewDecoder(bytes.NewReader(data[arrayStart:]))

	// Consume the opening [
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("failed to parse items array: %w", err)
	}

	// Pre-allocate with estimated capacity
	estimatedItems := len(data) / 300
	if estimatedItems < 10 {
		estimatedItems = 10
	}
	refs := make([]NameRef, 0, estimatedItems)

	// Stream through array items using pooled structs
	for dec.More() {
		it := itemPool.Get().(*K8sItemPartial)
		// Reset fields that might have data from previous use
		it.Metadata.Name = ""
		it.Metadata.Namespace = ""
		it.Metadata.CreationTimestamp = ""
		it.Metadata.Labels = nil
		it.Metadata.Annotations = nil
		it.Metadata.OwnerReferences = nil
		it.Spec = nil
		it.Status = nil

		if err := dec.Decode(it); err != nil {
			itemPool.Put(it)
			return nil, fmt.Errorf("failed to decode item: %w", err)
		}
		refs = append(refs, processItem(it))
		itemPool.Put(it)
	}

	return refs, nil
}

// processItem converts a K8sItemPartial to a NameRef
func processItem(it *K8sItemPartial) NameRef {
	var created time.Time
	if it.Metadata.CreationTimestamp != "" {
		if t, err := time.Parse(time.RFC3339, it.Metadata.CreationTimestamp); err == nil {
			created = t
		}
	}

	// Performance: pre-allocate slices with estimated capacity
	reasons := make([]string, 0, 4)
	var phase string
	totalRestarts := 0
	notReady := 0
	var reasonsByContainer map[string][]string

	if it.Status != nil {
		if it.Status.Phase != "" {
			phase = it.Status.Phase
			reasons = append(reasons, it.Status.Phase)
		}
		if len(it.Status.ContainerStatuses) > 0 {
			reasonsByContainer = make(map[string][]string, len(it.Status.ContainerStatuses))
		}
		for _, cs := range it.Status.ContainerStatuses {
			totalRestarts += cs.RestartCount
			if !cs.Ready {
				notReady++
			}
			if cs.State != nil {
				if cs.State.Waiting != nil && cs.State.Waiting.Reason != "" {
					reasons = append(reasons, cs.State.Waiting.Reason)
					reasonsByContainer[cs.Name] = append(reasonsByContainer[cs.Name], cs.State.Waiting.Reason)
				}
				if cs.State.Terminated != nil && cs.State.Terminated.Reason != "" {
					reasons = append(reasons, cs.State.Terminated.Reason)
					reasonsByContainer[cs.Name] = append(reasonsByContainer[cs.Name], cs.State.Terminated.Reason)
				}
				if cs.State.Running != nil {
					reasons = append(reasons, "Running")
					reasonsByContainer[cs.Name] = append(reasonsByContainer[cs.Name], "Running")
				}
			}
		}
	}

	// Performance: pre-allocate owners slice
	owners := make([]string, 0, len(it.Metadata.OwnerReferences))
	for _, o := range it.Metadata.OwnerReferences {
		if o.Kind != "" && o.Name != "" {
			owners = append(owners, o.Kind+"/"+o.Name)
		}
	}

	nodeName := ""
	if it.Spec != nil {
		nodeName = it.Spec.NodeName
	}

	return NameRef{
		Namespace:          it.Metadata.Namespace,
		Name:               it.Metadata.Name,
		CreatedAt:          created,
		PodReasons:         reasons,
		PodPhase:           phase,
		Labels:             it.Metadata.Labels,
		Annotations:        it.Metadata.Annotations,
		NodeName:           nodeName,
		TotalRestarts:      totalRestarts,
		NotReadyContainers: notReady,
		ReasonsByContainer: reasonsByContainer,
		Owners:             owners,
	}
}
