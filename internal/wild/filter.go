package wild

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// filter decides which discovered objects a command applies to.
type filter struct {
	opts      CLIOptions
	matcher   Matcher
	nodeRegex []*regexp.Regexp
	now       time.Time
}

// newFilter compiles the patterns in opts, so that an invalid one is reported before any
// object is checked.
func newFilter(opts CLIOptions) (*filter, error) {
	f := &filter{opts: opts, now: time.Now()}
	m := &f.matcher
	m.Mode = opts.Mode
	m.Includes = opts.Include
	m.Excludes = opts.Exclude
	m.IgnoreCase = opts.IgnoreCase
	m.FuzzyMaxDistance = opts.FuzzyMaxDistance
	m.NsExact = opts.NsExact
	m.NsPrefix = opts.NsPrefix

	var err error
	if opts.Mode == MatchRegex {
		flags := ""
		if opts.IgnoreCase {
			flags = "(?i)"
		}
		if m.IncludeRegexes, err = compileAll("include", flags, opts.Include); err != nil {
			return nil, err
		}
		if m.ExcludeRegexes, err = compileAll("exclude", flags, opts.Exclude); err != nil {
			return nil, err
		}
	}
	if m.NsRegex, err = compileAll("namespace", "", opts.NsRegex); err != nil {
		return nil, err
	}
	if m.LabelKeyRegex, err = compileAll("label-key", "", opts.LabelKeyRegex); err != nil {
		return nil, err
	}
	if m.AnnotationKeyRegex, err = compileAll("annotation-key", "", opts.AnnotationKeyRegex); err != nil {
		return nil, err
	}
	if f.nodeRegex, err = compileAll("node", "", opts.NodeRegex); err != nil {
		return nil, err
	}
	if m.LabelFilters, err = compileValueFilters("label", opts.LabelFilters); err != nil {
		return nil, err
	}
	if m.AnnotationFilters, err = compileValueFilters("annotation", opts.AnnotationFilters); err != nil {
		return nil, err
	}
	m.LabelFiltersByKey, m.LabelFiltersHaveDuplicates = groupByKey(m.LabelFilters)
	m.AnnotationFiltersByKey, m.AnnotationFiltersHaveDuplicates = groupByKey(m.AnnotationFilters)
	return f, nil
}

func compileAll(what, flags string, patterns []string) ([]*regexp.Regexp, error) {
	out := make([]*regexp.Regexp, 0, len(patterns))
	for _, pattern := range patterns {
		re, err := regexp.Compile(flags + pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid %s regex %q: %w", what, pattern, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// compileValueFilters returns a copy of the filters with their regexes compiled.
func compileValueFilters(what string, filters []LabelFilter) ([]LabelFilter, error) {
	out := slices.Clone(filters)
	for i, lf := range out {
		if lf.Mode != LabelRegex {
			continue
		}
		re, err := regexp.Compile(lf.Pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid %s regex for key %q (pattern %q): %w", what, lf.Key, lf.Pattern, err)
		}
		out[i].CompiledRegex = re
	}
	return out, nil
}

// groupByKey groups filters by key, and reports whether any key has more than one.
func groupByKey(filters []LabelFilter) (map[string][]LabelFilter, bool) {
	byKey := make(map[string][]LabelFilter, len(filters))
	for _, lf := range filters {
		byKey[lf.Key] = append(byKey[lf.Key], lf)
	}
	return byKey, len(byKey) < len(filters)
}

// allows reports whether an object passes every filter.
func (f *filter) allows(r NameRef) bool {
	return f.matcher.NamespaceAllowed(r.Namespace) &&
		f.matcher.MatchesRef(r.Namespace, r.Name) &&
		f.matcher.LabelsAllowed(r.Labels) &&
		f.matcher.AnnotationsAllowed(r.Annotations) &&
		f.ageAllowed(r) &&
		nodeAllowed(r.NodeName, f.opts.NodeExact, f.opts.NodePrefix, f.nodeRegex) &&
		f.podAllowed(r)
}

func (f *filter) ageAllowed(r NameRef) bool {
	age := f.now.Sub(r.CreatedAt)
	if f.opts.OlderThan > 0 && age < f.opts.OlderThan {
		return false
	}
	return f.opts.YoungerThan <= 0 || age <= f.opts.YoungerThan
}

// hasPodFilters reports whether opts has filters that only make sense for pods.
func hasPodFilters(opts CLIOptions) bool {
	return len(opts.PodStatuses) > 0 || opts.Unhealthy || opts.RestartExpr != "" ||
		opts.ContainersNotReady || len(opts.ReasonFilters) > 0
}

func (f *filter) podAllowed(r NameRef) bool {
	o := f.opts
	if len(o.PodStatuses) > 0 && !slices.ContainsFunc(o.PodStatuses, func(s string) bool { return hasPodStatus(r, s) }) {
		return false
	}
	if o.RestartExpr != "" && !compareIntExpr(r.TotalRestarts, o.RestartExpr) {
		return false
	}
	if o.ContainersNotReady && r.NotReadyContainers == 0 {
		return false
	}
	if len(o.ReasonFilters) > 0 && !reasonsMatch(r, o.ReasonFilters, o.ContainerScope) {
		return false
	}
	return !o.Unhealthy || !(isCleanRunning(r) || strings.EqualFold(r.PodPhase, "Succeeded"))
}

// hasPodStatus matches a status against the pod phase, or against the container reasons if it
// is not a phase. Running means clean Running: a pod in CrashLoopBackOff does not count.
func hasPodStatus(r NameRef, status string) bool {
	switch strings.ToLower(status) {
	case "running":
		return isCleanRunning(r)
	case "pending", "succeeded", "failed", "unknown":
		return strings.EqualFold(r.PodPhase, status)
	}
	return containsFold(r.PodReasons, status)
}

// isCleanRunning reports whether the pod is in the Running phase and all its containers run.
func isCleanRunning(r NameRef) bool {
	return strings.EqualFold(r.PodPhase, "Running") &&
		!slices.ContainsFunc(r.PodReasons, func(reason string) bool { return !strings.EqualFold(reason, "Running") })
}

func containsFold(values []string, want string) bool {
	return slices.ContainsFunc(values, func(v string) bool { return strings.EqualFold(v, want) })
}

// nodeAllowed reports whether a node passes any of the node filters, or there are none.
func nodeAllowed(node string, exact, prefixes []string, regexes []*regexp.Regexp) bool {
	if len(exact) == 0 && len(prefixes) == 0 && len(regexes) == 0 {
		return true
	}
	return slices.Contains(exact, node) ||
		slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(node, p) }) ||
		slices.ContainsFunc(regexes, func(re *regexp.Regexp) bool { return re.MatchString(node) })
}

func compareIntExpr(val int, expr string) bool {
	// Supports >N, >=N, <N, <=N, =N or just N (treated as =N)
	op := ""
	numStr := expr
	if strings.HasPrefix(expr, ">=") || strings.HasPrefix(expr, "<=") {
		op = expr[:2]
		numStr = expr[2:]
	} else if strings.HasPrefix(expr, ">") || strings.HasPrefix(expr, "<") || strings.HasPrefix(expr, "=") {
		op = expr[:1]
		numStr = expr[1:]
	} else {
		op = "="
	}
	n := 0
	for i := 0; i < len(numStr); i++ {
		c := numStr[i]
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	switch op {
	case ">":
		return val > n
	case ">=":
		return val >= n
	case "<":
		return val < n
	case "<=":
		return val <= n
	case "=":
		return val == n
	default:
		return false
	}
}

// reasonsMatch reports whether a pod has all the wanted container reasons, optionally in one
// named container.
func reasonsMatch(r NameRef, reasons []string, container string) bool {
	have := r.PodReasons
	if container != "" {
		have = r.ReasonsByContainer[container]
	}
	for _, want := range reasons {
		if !containsFold(have, want) {
			return false
		}
	}
	return true
}
