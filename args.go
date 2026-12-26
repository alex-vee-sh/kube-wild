package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Verb string

const (
	VerbGet      Verb = "get"
	VerbDelete   Verb = "delete"
	VerbDescribe Verb = "describe"
	VerbTop      Verb = "top"
)

type MatchMode int

const (
	MatchGlob MatchMode = iota
	MatchRegex
	MatchContains
	MatchFuzzy
)

type CLIOptions struct {
	Verb       Verb
	Resource   string
	Include    []string
	Exclude    []string
	Mode       MatchMode
	IgnoreCase bool
	BatchSize  int
	Yes        bool
	DryRun     bool
	NoColor    bool
	Preview    string // "list" (default) or "table"
	// Namespace filters (applied after discovery)
	NsExact  []string
	NsPrefix []string
	NsRegex  []string
	// Safety
	ConfirmThreshold int
	ServerDryRun     bool
	Fuzzy            bool
	FuzzyMaxDistance int
	OlderThan        time.Duration
	YoungerThan      time.Duration
	PodStatuses      []string
	Unhealthy        bool
	Debug            bool
	FailIfEmpty      bool

	// Label filtering and grouping
	LabelFilters   []LabelFilter
	GroupByLabel   string
	ColorizeLabels bool

	// Label key presence by regex
	LabelKeyRegex []string

	// Annotation filtering
	AnnotationFilters  []LabelFilter
	AnnotationKeyRegex []string

	// Node filters
	NodeExact  []string
	NodePrefix []string
	NodeRegex  []string

	// Pod container health
	RestartExpr        string // e.g., ">3", "<=1"
	ContainersNotReady bool
	ReasonFilters      []string
	ContainerScope     string // container name to scope reason/restart checks

	// Flags that choose the cluster and user, sent with every kubectl call
	ConnectionFlags []string
	// Raw flags for discovery `kubectl get ... -o json`
	DiscoveryFlags []string
	// Raw flags for final `kubectl <verb> ...`
	FinalFlags []string

	// Whether discovery used -A (affects final name formatting)
	AllNamespaces bool
	// Namespace from -n/--namespace if provided
	Namespace string
	// Extra args after `--` are appended to FinalFlags only
	ExtraFinal []string
}

func defaultCLIOptions() CLIOptions {
	return CLIOptions{
		Mode:      MatchGlob,
		BatchSize: 200,
	}
}

// parseArgs parses plugin args. Expected minimal form:
// wild <verb> <resource> <pattern> [flags...] [-- extra]
// Supported plugin flags (stripped):
//
//	--regex, --contains, --match <p>, --exclude <p>, --ignore-case
//	--yes, -y, --dry-run, --batch-size <n>
//
// Known kubectl flags are forwarded to the calls they apply to (see kubectl_flags.go);
// unknown flags are an error. -A and -n/--namespace affect discovery and final.
func parseArgs(argv []string) (CLIOptions, error) {
	opts := defaultCLIOptions()
	opts.Verb = Verb(argv[0])
	switch opts.Verb {
	case VerbGet, VerbDelete, VerbDescribe, VerbTop:
	default:
		return opts, fmt.Errorf("unknown verb: %s", argv[0])
	}

	// split on -- to collect ExtraFinal flags
	var head []string
	var tail []string
	if idx := indexOf(argv, "--"); idx >= 0 {
		head = argv[:idx]
		tail = argv[idx+1:]
	} else {
		head = argv
	}

	// Format: <verb> [<resource>] [<pattern>] [flags...]
	// Resource defaults to pods if absent or if the next token is a flag.
	// Don't normalize it here: kubectl itself handles shortnames and singular forms.
	opts.Resource = "pods"
	rest := head[1:]
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		opts.Resource = rest[0]
		rest = rest[1:]
	}
	var flags []string
	for _, arg := range rest {
		flags = append(flags, expandFlag(arg)...)
	}
	var prefixes []string

	// process flags, splitting plugin vs passthrough
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		// plugin flags
		switch f {
		case "--debug":
			opts.Debug = true
			continue
		case "--regex":
			opts.Mode = MatchRegex
			continue
		case "--contains":
			opts.Mode = MatchContains
			continue
		case "--fuzzy":
			opts.Mode = MatchFuzzy
			opts.Fuzzy = true
			if opts.FuzzyMaxDistance == 0 {
				opts.FuzzyMaxDistance = 1
			}
			continue
		case "--fuzzy-distance":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--fuzzy-distance requires a value")
			}
			n, err := strconv.Atoi(flags[i+1])
			if err != nil || n < 1 {
				return opts, fmt.Errorf("--fuzzy-distance must be >= 1")
			}
			opts.FuzzyMaxDistance = n
			opts.Mode = MatchFuzzy
			opts.Fuzzy = true
			i++
			continue
		case "--prefix":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--prefix requires a value")
			}
			prefixes = append(prefixes, flags[i+1])
			i++
			continue
		case "-p":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("-p requires a value")
			}
			prefixes = append(prefixes, flags[i+1])
			i++
			continue
		case "--ignore-case":
			opts.IgnoreCase = true
			continue
		case "--no-color":
			opts.NoColor = true
			continue
		case "--preview":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--preview requires a value (list|table)")
			}
			opts.Preview = flags[i+1]
			i++
			continue
		case "--yes", "-y":
			opts.Yes = true
			continue
		case "--dry-run", "--dry-run=client", "--dry-run=true":
			opts.DryRun = true
			continue
		case "--dry-run=server":
			opts.ServerDryRun = true
			continue
		case "--match":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--match requires a value")
			}
			opts.Include = append(opts.Include, flags[i+1])
			i++
			continue
		case "--exclude":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--exclude requires a value")
			}
			opts.Exclude = append(opts.Exclude, flags[i+1])
			i++
			continue
		case "--batch-size":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--batch-size requires a value")
			}
			n, err := strconv.Atoi(flags[i+1])
			if err != nil || n <= 0 {
				return opts, fmt.Errorf("--batch-size must be a positive integer")
			}
			opts.BatchSize = n
			i++
			continue
		case "--ns":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--ns requires a value")
			}
			opts.NsExact = append(opts.NsExact, flags[i+1])
			i++
			continue
		case "--ns-prefix":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--ns-prefix requires a value")
			}
			opts.NsPrefix = append(opts.NsPrefix, flags[i+1])
			i++
			continue
		case "--ns-regex":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--ns-regex requires a value")
			}
			opts.NsRegex = append(opts.NsRegex, flags[i+1])
			i++
			continue
		case "--confirm-threshold":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--confirm-threshold requires a value")
			}
			n, err := strconv.Atoi(flags[i+1])
			if err != nil || n < 0 {
				return opts, fmt.Errorf("--confirm-threshold must be a non-negative integer")
			}
			opts.ConfirmThreshold = n
			i++
			continue
		case "--server-dry-run":
			opts.ServerDryRun = true
			continue
		case "--older-than":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--older-than requires a duration value (e.g., 15m, 2h, 7d)")
			}
			d, err := parseDuration(flags[i+1])
			if err != nil {
				return opts, fmt.Errorf("invalid duration for --older-than: %w", err)
			}
			opts.OlderThan = d
			i++
			continue
		case "--younger-than":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--younger-than requires a duration value (e.g., 15m, 2h, 7d)")
			}
			d, err := parseDuration(flags[i+1])
			if err != nil {
				return opts, fmt.Errorf("invalid duration for --younger-than: %w", err)
			}
			opts.YoungerThan = d
			i++
			continue
		case "--pod-status":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--pod-status requires a value")
			}
			opts.PodStatuses = append(opts.PodStatuses, flags[i+1])
			i++
			continue
		case "--unhealthy", "-unhealthy":
			opts.Unhealthy = true
			continue
		case "--fail-if-empty":
			opts.FailIfEmpty = true
			continue
		case "--label":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--label requires key=pattern")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelGlob)
			if err != nil {
				return opts, err
			}
			opts.LabelFilters = append(opts.LabelFilters, lf)
			continue
		case "--label-prefix":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--label-prefix requires key=prefix")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelPrefix)
			if err != nil {
				return opts, err
			}
			opts.LabelFilters = append(opts.LabelFilters, lf)
			continue
		case "--label-contains":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--label-contains requires key=substr")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelContains)
			if err != nil {
				return opts, err
			}
			opts.LabelFilters = append(opts.LabelFilters, lf)
			continue
		case "--label-regex":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--label-regex requires key=regex")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelRegex)
			if err != nil {
				return opts, err
			}
			opts.LabelFilters = append(opts.LabelFilters, lf)
			continue
		case "--label-key-regex":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--label-key-regex requires a regex")
			}
			opts.LabelKeyRegex = append(opts.LabelKeyRegex, flags[i+1])
			i++
			continue
		case "--annotation":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--annotation requires key=pattern")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelGlob)
			if err != nil {
				return opts, fmt.Errorf("--annotation requires key=pattern")
			}
			opts.AnnotationFilters = append(opts.AnnotationFilters, lf)
			continue
		case "--annotation-prefix":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--annotation-prefix requires key=prefix")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelPrefix)
			if err != nil {
				return opts, fmt.Errorf("--annotation-prefix requires key=prefix")
			}
			opts.AnnotationFilters = append(opts.AnnotationFilters, lf)
			continue
		case "--annotation-contains":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--annotation-contains requires key=substr")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelContains)
			if err != nil {
				return opts, fmt.Errorf("--annotation-contains requires key=substr")
			}
			opts.AnnotationFilters = append(opts.AnnotationFilters, lf)
			continue
		case "--annotation-regex":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--annotation-regex requires key=regex")
			}
			kv := flags[i+1]
			i++
			lf, err := parseLabelKV(kv, LabelRegex)
			if err != nil {
				return opts, fmt.Errorf("--annotation-regex requires key=regex")
			}
			opts.AnnotationFilters = append(opts.AnnotationFilters, lf)
			continue
		case "--annotation-key-regex":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--annotation-key-regex requires a regex")
			}
			opts.AnnotationKeyRegex = append(opts.AnnotationKeyRegex, flags[i+1])
			i++
			continue
		case "--node":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--node requires a value")
			}
			opts.NodeExact = append(opts.NodeExact, flags[i+1])
			i++
			continue
		case "--node-prefix":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--node-prefix requires a value")
			}
			opts.NodePrefix = append(opts.NodePrefix, flags[i+1])
			i++
			continue
		case "--node-regex":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--node-regex requires a value")
			}
			opts.NodeRegex = append(opts.NodeRegex, flags[i+1])
			i++
			continue
		case "--restarts":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--restarts requires an expression like >3 or <=1")
			}
			opts.RestartExpr = flags[i+1]
			i++
			continue
		case "--containers-not-ready":
			opts.ContainersNotReady = true
			continue
		case "--reason":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--reason requires a value (e.g., OOMKilled)")
			}
			opts.ReasonFilters = append(opts.ReasonFilters, flags[i+1])
			i++
			continue
		case "--container-name":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--container-name requires a value")
			}
			opts.ContainerScope = flags[i+1]
			i++
			continue
		case "--group-by-label":
			if i+1 >= len(flags) {
				return opts, fmt.Errorf("--group-by-label requires a key")
			}
			opts.GroupByLabel = flags[i+1]
			i++
			continue
		case "--colorize-labels":
			opts.ColorizeLabels = true
			continue
		}

		// discovery-affecting passthrough flags we track specially
		if f == "-A" || f == "--all-namespaces" {
			opts.AllNamespaces = true
			opts.DiscoveryFlags = append(opts.DiscoveryFlags, f)
			continue
		}
		if f == "-n" || f == "--namespace" {
			// Support wildcard namespace filtering via -n "xyz*" across namespaces.
			// If the provided namespace contains glob characters, treat it as a filter
			// (NsPrefix/NsRegex) and force discovery with -A. Do not forward -n to discovery.
			if i+1 < len(flags) && !strings.HasPrefix(flags[i+1], "-") {
				val := flags[i+1]

				if containsGlob(val) {
					// Simple optimization: trailing '*' with no other glob -> prefix
					if strings.HasSuffix(val, "*") && !strings.ContainsAny(val[:len(val)-1], "*?") {
						opts.NsPrefix = append(opts.NsPrefix, strings.TrimSuffix(val, "*"))
					} else {
						opts.NsRegex = append(opts.NsRegex, globToRegex(val))
					}
					opts.AllNamespaces = true
					// Ensure discovery uses -A; do not append -n pattern
					opts.DiscoveryFlags = append(opts.DiscoveryFlags, "-A")
					i++
					continue
				}
				// Exact namespace: forward to discovery and remember for final invocations
				opts.DiscoveryFlags = append(opts.DiscoveryFlags, f)
				opts.Namespace = val
				opts.DiscoveryFlags = append(opts.DiscoveryFlags, val)
				i++
				continue
			}
			// No value; just forward flag to discovery (kubectl will error and surface normally)
			opts.DiscoveryFlags = append(opts.DiscoveryFlags, f)
			continue
		}
		// Check if this looks like a pattern (non-flag token) rather than a passthrough flag
		// Patterns can appear anywhere in the command, not just at position 2
		if !strings.HasPrefix(f, "-") {
			// This is a positional argument (likely a pattern), add to includes
			opts.Include = append(opts.Include, f)
			continue
		}

		used, err := opts.addKubectlFlag(flags, i)
		if err != nil {
			return opts, err
		}
		i += used - 1
	}

	// Prefixes are written in the pattern language of the chosen mode
	for _, p := range prefixes {
		switch opts.Mode {
		case MatchGlob:
			opts.Include = append(opts.Include, p+"*")
		case MatchRegex:
			opts.Include = append(opts.Include, "^"+regexp.QuoteMeta(p))
		default:
			return opts, fmt.Errorf("--prefix/-p cannot be combined with --contains or --fuzzy")
		}
	}
	// Without any pattern, match everything
	if len(opts.Include) == 0 {
		switch opts.Mode {
		case MatchGlob:
			opts.Include = []string{"*"}
		case MatchRegex:
			opts.Include = []string{".*"}
		default:
			opts.Include = []string{""}
		}
	}

	// Stern-like behavior: in glob mode, a pattern with no wildcards is treated as prefix.
	// e.g. "kubectl wild get pods x" matches xabx, xyzp, x123 (same as stern x).
	if opts.Mode == MatchGlob {
		for i := range opts.Include {
			if !containsGlob(opts.Include[i]) && opts.Include[i] != "*" {
				opts.Include[i] = opts.Include[i] + "*"
			}
		}
	}

	opts.ExtraFinal = append(opts.ExtraFinal, tail...)

	return opts, nil
}

func indexOf(ss []string, s string) int {
	for i, v := range ss {
		if v == s {
			return i
		}
	}
	return -1
}

// parseDuration parses a duration string. Supports Go units (h, m, s, etc.) and "d" for days (e.g. 7d).
func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if len(s) > 0 && s[len(s)-1] == 'd' {
		n, err := strconv.ParseFloat(strings.TrimSpace(s[:len(s)-1]), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid days value %q", s)
		}
		return time.Duration(n * 24 * float64(time.Hour)), nil
	}
	return time.ParseDuration(s)
}

// containsGlob returns true if s contains shell-style glob characters.
func containsGlob(s string) bool {
	return strings.ContainsAny(s, "*?")
}

// globToRegex converts a shell-style glob pattern to a full-string regex.
// Example: "prod-*" -> "^prod-.*$" ; "*prod?" -> ".*prod.$"
func globToRegex(glob string) string {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		case '.', '+', '(', ')', '|', '^', '$', '[', ']', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("$")
	return b.String()
}
