package wild

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

// K8sItemPartial is a single item for streaming JSON parsing
type K8sItemPartial struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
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
	args = append(args, filterOutputFlags(discoveryFlags)...)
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
		it.APIVersion = ""
		it.Kind = ""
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
		APIVersion:         it.APIVersion,
		Kind:               it.Kind,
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
