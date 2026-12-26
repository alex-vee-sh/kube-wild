package wild

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

type matchedRef struct {
	apiVersion, kind string
	ns, name         string
	labels           map[string]string
}

// errNoMatch is a sentinel returned when --fail-if-empty is set and nothing matched.
// Run detects it and exits 1 without printing an additional message.
var errNoMatch = fmt.Errorf("")

func printUsage() {
	fmt.Fprintf(os.Stderr, "Usage:\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild (get|delete|describe|top) [resource] [pattern] [flags...] [-- extra]\n\n")
	fmt.Fprintf(os.Stderr, "Key flags:\n")
	fmt.Fprintf(os.Stderr, "  Matching (default: glob; bare pattern like 'x' matches names starting with 'x', stern-style):\n")
	fmt.Fprintf(os.Stderr, "    --regex              Use regex matching for pattern\n")
	fmt.Fprintf(os.Stderr, "    --contains           Use substring matching for pattern\n")
	fmt.Fprintf(os.Stderr, "    --fuzzy              Use fuzzy matching (handles hashed pod names)\n")
	fmt.Fprintf(os.Stderr, "    --fuzzy-distance N   Max edit distance for fuzzy matching (default: 1)\n")
	fmt.Fprintf(os.Stderr, "    --prefix/-p VAL      Match names starting with VAL\n")
	fmt.Fprintf(os.Stderr, "    --match VAL          Add include pattern (repeatable)\n")
	fmt.Fprintf(os.Stderr, "    --exclude VAL        Add exclude pattern (repeatable)\n")
	fmt.Fprintf(os.Stderr, "    --ignore-case        Case-insensitive matching\n\n")
	fmt.Fprintf(os.Stderr, "  Scope:\n")
	fmt.Fprintf(os.Stderr, "    -n, --namespace NS   Target namespace (supports wildcards like 'prod-*')\n")
	fmt.Fprintf(os.Stderr, "    -A, --all-namespaces Discover across all namespaces\n")
	fmt.Fprintf(os.Stderr, "    --ns NS              Filter to exact namespace (repeatable)\n")
	fmt.Fprintf(os.Stderr, "    --ns-prefix PFX      Filter namespaces by prefix (repeatable)\n")
	fmt.Fprintf(os.Stderr, "    --ns-regex RE        Filter namespaces by regex (repeatable)\n\n")
	fmt.Fprintf(os.Stderr, "  Labels:\n")
	fmt.Fprintf(os.Stderr, "    --label key=glob         Filter by label value glob (repeatable)\n")
	fmt.Fprintf(os.Stderr, "    --label-prefix key=pfx   Filter by label value prefix\n")
	fmt.Fprintf(os.Stderr, "    --label-contains key=sub Filter by label value substring\n")
	fmt.Fprintf(os.Stderr, "    --label-regex key=re     Filter by label value regex\n")
	fmt.Fprintf(os.Stderr, "    --label-key-regex RE     Require label key matching regex\n")
	fmt.Fprintf(os.Stderr, "    --group-by-label KEY     Add -L column and group output by label\n")
	fmt.Fprintf(os.Stderr, "    --colorize-labels        Show colored summary when grouping\n\n")
	fmt.Fprintf(os.Stderr, "  Annotations:\n")
	fmt.Fprintf(os.Stderr, "    --annotation key=glob         Filter by annotation value glob\n")
	fmt.Fprintf(os.Stderr, "    --annotation-prefix key=pfx   Filter by annotation value prefix\n")
	fmt.Fprintf(os.Stderr, "    --annotation-contains key=sub Filter by annotation value substring\n")
	fmt.Fprintf(os.Stderr, "    --annotation-regex key=re     Filter by annotation value regex\n")
	fmt.Fprintf(os.Stderr, "    --annotation-key-regex RE     Require annotation key matching regex\n\n")
	fmt.Fprintf(os.Stderr, "  Pod health:\n")
	fmt.Fprintf(os.Stderr, "    --pod-status STATUS      Filter by pod phase/status (Running, Pending, etc.)\n")
	fmt.Fprintf(os.Stderr, "    --unhealthy              Show only unhealthy pods (not clean Running/Succeeded)\n")
	fmt.Fprintf(os.Stderr, "    --older-than DURATION    Filter pods older than duration (e.g., 1h, 7d)\n")
	fmt.Fprintf(os.Stderr, "    --younger-than DURATION  Filter pods younger than duration\n")
	fmt.Fprintf(os.Stderr, "    --restarts EXPR          Filter by restart count (>N, >=N, <N, <=N, =N)\n")
	fmt.Fprintf(os.Stderr, "    --containers-not-ready   Show pods with not-ready containers\n")
	fmt.Fprintf(os.Stderr, "    --reason REASON          Filter by container reason (OOMKilled, CrashLoopBackOff)\n")
	fmt.Fprintf(os.Stderr, "    --container-name NAME    Scope reason filter to specific container\n\n")
	fmt.Fprintf(os.Stderr, "  Node filters:\n")
	fmt.Fprintf(os.Stderr, "    --node NAME          Filter pods on exact node (repeatable)\n")
	fmt.Fprintf(os.Stderr, "    --node-prefix PFX    Filter pods on nodes by prefix\n")
	fmt.Fprintf(os.Stderr, "    --node-regex RE      Filter pods on nodes by regex\n\n")
	fmt.Fprintf(os.Stderr, "  Safety (delete):\n")
	fmt.Fprintf(os.Stderr, "    --dry-run            Preview without deleting\n")
	fmt.Fprintf(os.Stderr, "    --server-dry-run     Server-side dry-run\n")
	fmt.Fprintf(os.Stderr, "    --confirm-threshold N  Block if matches > N (unless -y)\n")
	fmt.Fprintf(os.Stderr, "    --yes/-y             Skip confirmation prompt\n")
	fmt.Fprintf(os.Stderr, "    --preview [list|table]  Preview format\n")
	fmt.Fprintf(os.Stderr, "    --no-color           Disable colored output\n\n")
	fmt.Fprintf(os.Stderr, "  Other:\n")
	fmt.Fprintf(os.Stderr, "    --batch-size N       Objects per kubectl delete/describe call (default: 200)\n")
	fmt.Fprintf(os.Stderr, "    --fail-if-empty      Exit 1 if no resources matched (for scripting)\n")
	fmt.Fprintf(os.Stderr, "    --debug              Show debug output\n")
	fmt.Fprintf(os.Stderr, "    --version/-v         Show version\n")
	fmt.Fprintf(os.Stderr, "    --help/-h            Show this help\n\n")
	fmt.Fprintf(os.Stderr, "Examples:\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get pods x -n default                 # Stern-style: pods whose name starts with x\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get pods 'api-*' -n default            # Glob match\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get pods --regex '^(api|web)-' -A      # Regex across all ns\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get svc -n 'prod-*'                   # Namespace wildcard\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get pods -A --label 'app=web-*'       # Label filter\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get pods -A --restarts '>0'           # Restarted pods\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild get pods -A --unhealthy               # Unhealthy pods\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild top pods 'api-*' -n prod              # Resource usage\n")
	fmt.Fprintf(os.Stderr, "  kubectl wild delete pods -p te -n default          # Delete with confirm\n")
}

// Run executes a kubectl-wild command line and returns the process exit code.
// version is the text that --version prints.
func Run(argv []string, version string) int {
	if len(argv) == 0 {
		printUsage()
		return 2
	}
	if argv[0] == "help" || wantsHelp(argv) {
		printUsage()
		return 0
	}
	if argv[0] == "-v" || argv[0] == "--version" || argv[0] == "version" {
		fmt.Println("kubectl-wild " + version)
		return 0
	}

	opts, err := parseArgs(argv)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err := runCommand(ExecRunner{}, opts); err != nil {
		if err != errNoMatch {
			fmt.Fprintln(os.Stderr, err)
		}
		return 1
	}
	return 0
}

func wantsHelp(argv []string) bool {
	for _, arg := range argv {
		switch arg {
		case "--":
			return false
		case "-h", "--help":
			return true
		}
	}
	return false
}

// runVerbPassthrough passes through directly to kubectl without discovery/filtering
func runVerbPassthrough(runner Runner, opts CLIOptions) error {
	args := []string{string(opts.Verb), opts.Resource}
	// Add grouping label if requested
	if opts.Verb == VerbGet && opts.GroupByLabel != "" {
		if !containsFlag(opts.FinalFlags, "-L") && !containsFlagWithPrefix(opts.FinalFlags, "-L=") {
			args = append(args, "-L", opts.GroupByLabel)
		}
	}
	args = append(args, opts.DiscoveryFlags...)
	args = append(args, opts.FinalFlags...)
	args = append(args, opts.ExtraFinal...)
	return runner.RunKubectl(args)
}

// isPodResource reports whether a resource argument means pods.
func isPodResource(resource string) bool {
	switch strings.ToLower(resource) {
	case "pods", "pod", "po", "pods.v1", "pods.v1.":
		return true
	}
	return false
}

func runCommand(runner Runner, opts CLIOptions) error {
	if len(opts.ConnectionFlags) > 0 {
		runner = connectionRunner{Runner: runner, flags: opts.ConnectionFlags}
	}
	// Never ignore a filter: a wider match than the user asked for is dangerous with delete
	if hasPodFilters(opts) && !isPodResource(opts.Resource) {
		return fmt.Errorf("pod health filters (--unhealthy, --pod-status, --restarts, --containers-not-ready, --reason) only work with pods, got: %s", opts.Resource)
	}
	// Optimization: if pattern is "*" (match all) and no filters are applied, skip discovery
	// and pass through directly to kubectl for better performance
	// Only do this for simple cases - if there are special behaviors needed, use discovery
	hasPattern := len(opts.Include) > 0 && !(len(opts.Include) == 1 && opts.Include[0] == "*")
	hasFilters := len(opts.Exclude) > 0 ||
		len(opts.NsExact) > 0 || len(opts.NsPrefix) > 0 || len(opts.NsRegex) > 0 ||
		len(opts.LabelFilters) > 0 || len(opts.LabelKeyRegex) > 0 ||
		len(opts.AnnotationFilters) > 0 || len(opts.AnnotationKeyRegex) > 0 ||
		len(opts.NodeExact) > 0 || len(opts.NodePrefix) > 0 || len(opts.NodeRegex) > 0 ||
		opts.OlderThan > 0 || opts.YoungerThan > 0 ||
		len(opts.PodStatuses) > 0 || opts.Unhealthy ||
		opts.RestartExpr != "" || opts.ContainersNotReady || len(opts.ReasonFilters) > 0
	// Only passthrough for simple get cases: no pattern, no filters, no -A, no grouping
	// This avoids complex behaviors that need discovery (single-table -A, cluster-scoped handling, etc.)
	// Also skip passthrough if resource might need resolution (no dot = might be CRD shortname/singular)
	resourceMightNeedResolution := !strings.Contains(opts.Resource, ".")
	canPassthrough := !hasPattern && !hasFilters && opts.Verb == VerbGet &&
		!opts.AllNamespaces && opts.GroupByLabel == "" && !resourceMightNeedResolution
	if canPassthrough {
		// No filtering needed - pass through directly to kubectl
		if opts.Debug {
			fmt.Fprintf(os.Stderr, "[debug] skipping discovery (no filters), passing through to kubectl\n")
		}
		return runVerbPassthrough(runner, opts)
	}

	// kubectl itself resolves shortnames, singular forms and CRDs
	refs, err := discoverNames(runner, opts.Resource, opts.DiscoveryFlags)
	if err != nil {
		return err
	}
	if opts.Debug {
		// quick diagnostics: show discovered items and their reasons for pods
		fmt.Fprintf(os.Stderr, "[debug] discovered %d %s\n", len(refs), opts.Resource)
		fmt.Fprintf(os.Stderr, "[debug] mode=%v includes=%v excludes=%v ignoreCase=%v nsFilters: exact=%v prefix=%v regex=%v statuses=%v\n", opts.Mode, opts.Include, opts.Exclude, opts.IgnoreCase, opts.NsExact, opts.NsPrefix, opts.NsRegex, opts.PodStatuses)
		fmt.Fprintf(os.Stderr, "[debug] flags: AllNamespaces=%v Namespace=%q DiscoveryFlags=%v FinalFlags=%v\n", opts.AllNamespaces, opts.Namespace, opts.DiscoveryFlags, opts.FinalFlags)
		if isPodResource(opts.Resource) {
			shown := 0
			for _, r := range refs {
				if shown >= 50 { // cap output
					fmt.Fprintln(os.Stderr, "[debug] ... (truncated)")
					break
				}
				fmt.Fprintf(os.Stderr, "[debug] %s/%s reasons=%v\n", r.Namespace, r.Name, r.PodReasons)
				shown++
			}
		}
	}
	f, err := newFilter(opts)
	if err != nil {
		return err
	}
	var matched []matchedRef
	for _, r := range refs {
		if f.allows(r) {
			matched = append(matched, matchedRef{
				apiVersion: r.APIVersion, kind: r.Kind,
				ns: r.Namespace, name: r.Name, labels: r.Labels,
			})
		}
	}
	if opts.Debug {
		fmt.Fprintf(os.Stderr, "[debug] matched after filters: %d\n", len(matched))
		for i, m := range matched {
			if i >= 20 {
				fmt.Fprintln(os.Stderr, "[debug] ... (truncated)")
				break
			}
			fmt.Fprintf(os.Stderr, "[debug] keep %s/%s\n", m.ns, m.name)
		}
	}
	if len(matched) == 0 {
		fmt.Fprintf(os.Stderr, "No %s matched given criteria.\n", opts.Resource)
		fmt.Fprintf(os.Stderr, "Tip: use a prefix like 'name*' or --contains/--regex for other match modes.\n")
		if opts.FailIfEmpty {
			return errNoMatch
		}
		return nil
	}

	switch opts.Verb {
	case VerbGet:
		// If grouping by label, add -L <key> for kubectl get to keep native table output.
		// Print a colored summary ONLY when --colorize-labels is set.
		if opts.GroupByLabel != "" {
			if opts.ColorizeLabels {
				printLabelSummary(os.Stderr, opts, matched)
			}
			if !containsFlag(opts.FinalFlags, "-L") && !containsFlagWithPrefix(opts.FinalFlags, "-L=") {
				opts.FinalFlags = append([]string{"-L", opts.GroupByLabel}, opts.FinalFlags...)
			}
		}
		return runMatched(runner, "get", opts, matched)
	case VerbDescribe:
		return runMatched(runner, "describe", opts, matched)
	case VerbTop:
		return runTopVerb(runner, opts, matched)
	case VerbDelete:
		// Safety: confirm threshold BEFORE any interactive prompt
		if opts.ConfirmThreshold > 0 && len(matched) > opts.ConfirmThreshold && !opts.Yes {
			fmt.Printf("Matched %d items which exceeds confirm threshold %d. Aborting. Use -y to force.\n", len(matched), opts.ConfirmThreshold)
			return nil
		}
		if !opts.Yes && !opts.DryRun {
			previewMode := opts.Preview
			if previewMode == "" && opts.AllNamespaces {
				previewMode = "table"
			}
			if previewMode == "table" {
				if err := previewAsTable(runner, opts, matched); err != nil {
					return err
				}
			} else {
				previewAsList(opts, matched)
			}
			confirmed, err := promptYesNo(fmt.Sprintf("Delete %d %s? [y/N]: ", len(matched), opts.Resource))
			if err != nil {
				return err
			}
			if !confirmed {
				fmt.Println("Aborted.")
				return nil
			}
		}
		if opts.DryRun {
			var preview []string
			if opts.AllNamespaces {
				for _, m := range matched {
					preview = append(preview, m.ns+"/"+m.name)
				}
			} else {
				for _, m := range matched {
					preview = append(preview, m.name)
				}
			}
			fmt.Printf("[dry-run] Would delete %d %s: %s\n", len(matched), opts.Resource, strings.Join(preview, ", "))
			return nil
		}
		// Server-side dry-run
		if opts.ServerDryRun {
			opts.FinalFlags = append(opts.FinalFlags, "--dry-run=server")
		}
		return runMatched(runner, "delete", opts, matched)
	default:
		return fmt.Errorf("unsupported verb: %s", opts.Verb)
	}
}

func promptYesNo(prompt string) (bool, error) {
	// Always print confirmation prompt in bright red to draw attention
	fmt.Print("\x1b[31;1m" + prompt + "\x1b[0m")
	reader := bufio.NewReader(os.Stdin)
	text, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	t := strings.TrimSpace(text)
	if t == "y" || t == "Y" || strings.EqualFold(t, "yes") {
		return true, nil
	}
	return false, nil
}

func filterOutputFlags(flags []string) []string {
	// Drop any -o/--output flags (and their values) from the discovery call
	var filtered []string
	skipNext := false
	for i := 0; i < len(flags); i++ {
		if skipNext {
			skipNext = false
			continue
		}
		f := flags[i]
		if f == "-o" || f == "--output" {
			// skip flag and its value if present
			if i+1 < len(flags) && !strings.HasPrefix(flags[i+1], "-") {
				skipNext = true
			}
			continue
		}
		if strings.HasPrefix(f, "-o=") || strings.HasPrefix(f, "--output=") {
			continue
		}
		filtered = append(filtered, f)
	}
	return filtered
}

func stripAllNamespacesFlag(flags []string) []string {
	var out []string
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f == "-A" || f == "--all-namespaces" {
			continue
		}
		out = append(out, f)
	}
	return out
}

func stripNamespaceFlag(flags []string) []string {
	var out []string
	skipNext := false
	for i := 0; i < len(flags); i++ {
		if skipNext {
			skipNext = false
			continue
		}
		f := flags[i]
		if f == "-n" || f == "--namespace" {
			if i+1 < len(flags) && !strings.HasPrefix(flags[i+1], "-") {
				skipNext = true
			}
			continue
		}
		out = append(out, f)
	}
	return out
}

// runTopVerb handles kubectl top command (pods/nodes)
func runTopVerb(runner Runner, opts CLIOptions, matched []matchedRef) error {
	// Map resource to kubectl top subcommand
	resourceLower := strings.ToLower(opts.Resource)
	var topSubcommand string
	switch resourceLower {
	case "pod", "pods", "po":
		topSubcommand = "pods"
	case "node", "nodes", "no":
		topSubcommand = "nodes"
	default:
		return fmt.Errorf("kubectl top only supports pods and nodes, got: %s", opts.Resource)
	}

	// Build targets and flags
	var targets []string
	for _, m := range matched {
		targets = append(targets, m.name)
	}

	finalFlags := opts.FinalFlags
	// For pods, handle namespace scoping
	// Note: kubectl top pods with -n doesn't accept multiple pod names,
	// so if we have multiple targets, we need to call without pod names
	// and let kubectl show all pods in the namespace (we've already filtered)
	if topSubcommand == "pods" {
		if opts.AllNamespaces {
			finalFlags = append([]string{"-A"}, stripNamespaceFlag(finalFlags)...)
			// With -A, don't pass pod names (kubectl shows all)
			targets = []string{}
		} else if opts.Namespace != "" {
			finalFlags = append([]string{"-n", opts.Namespace}, stripNamespaceFlag(finalFlags)...)
			// With -n and multiple pods, kubectl top doesn't accept pod names
			// If we have exactly one pod, we can pass it; otherwise show all in namespace
			if len(targets) != 1 {
				targets = []string{}
			}
		}
	}
	// Without names, let a label or field selector still narrow what kubectl shows
	if topSubcommand == "pods" && len(targets) == 0 {
		finalFlags = append(finalFlags, stripAllNamespacesFlag(stripNamespaceFlag(opts.DiscoveryFlags))...)
	}
	// For nodes, remove any namespace flags (cluster-scoped)
	if topSubcommand == "nodes" {
		finalFlags = stripAllNamespacesFlag(stripNamespaceFlag(finalFlags))
		// kubectl top nodes can accept multiple node names
	}

	// Call kubectl top <subcommand> <targets...>
	// For oc, use "adm top" instead of "top"
	bin := os.Getenv("WILD_KUBECTL")
	if bin == "" {
		bin = os.Getenv("KUBECTL")
	}
	if bin == "" {
		bin = "kubectl"
	}
	var args []string
	if bin == "oc" {
		// oc uses "adm top" instead of "top"
		args = []string{"adm", "top", topSubcommand}
	} else {
		args = []string{"top", topSubcommand}
	}
	args = append(args, targets...)
	args = append(args, finalFlags...)
	args = append(args, opts.ExtraFinal...)
	return runner.RunKubectl(args)
}

const progressThreshold = 10 // show progress when not TTY and at least this many items

func isStderrTTY() bool {
	return term.IsTerminal(int(os.Stderr.Fd()))
}

// runMatched runs a verb on the matched objects. It passes them in a file rather than by
// name: kubectl looks up objects given by name at about 5 per second, but not those in a file.
func runMatched(runner Runner, verb string, opts CLIOptions, matched []matchedRef) error {
	flags := opts.FinalFlags
	batchSize := opts.BatchSize
	if verb == "get" {
		// One call, so that the output is one table
		batchSize = 0
		if opts.AllNamespaces && len(matched) > 0 && matched[0].ns != "" {
			flags = append([]string{"-A"}, flags...) // adds the NAMESPACE column
		}
	}
	if batchSize <= 0 {
		batchSize = len(matched)
	}
	total := len(matched)
	showProgress := verb == "delete" && total >= progressThreshold && !isStderrTTY()
	for start := 0; start < total; start += batchSize {
		end := min(start+batchSize, total)
		if showProgress {
			fmt.Fprintf(os.Stderr, "\rDelete %d/%d ...   ", end, total)
		}
		err := runOnFile(runner, verb, matched[start:end], append(append([]string{}, flags...), opts.ExtraFinal...))
		if err != nil {
			if showProgress {
				fmt.Fprintln(os.Stderr)
			}
			return err
		}
	}
	if showProgress {
		fmt.Fprintln(os.Stderr)
	}
	return nil
}

// runOnFile writes a manifest that identifies the objects and runs "kubectl <verb> -f" on it.
func runOnFile(runner Runner, verb string, matched []matchedRef, flags []string) error {
	type metadata struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace,omitempty"`
	}
	type object struct {
		APIVersion string   `json:"apiVersion"`
		Kind       string   `json:"kind"`
		Metadata   metadata `json:"metadata"`
	}
	items := make([]object, len(matched))
	for i, m := range matched {
		if m.apiVersion == "" || m.kind == "" {
			return fmt.Errorf("kubectl did not report the apiVersion and kind of %q", m.name)
		}
		items[i] = object{m.apiVersion, m.kind, metadata{m.name, m.ns}}
	}
	payload, err := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "List", "items": items})
	if err != nil {
		return err
	}
	// A file rather than stdin, because kubectl may need stdin for its own prompts
	tmp, err := os.CreateTemp("", "kubectl-wild-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(payload); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return runner.RunKubectl(append([]string{verb, "-f", tmp.Name()}, flags...))
}

func colorize(s string, red bool, noColor bool) string {
	if noColor {
		return s
	}
	if red {
		return "\x1b[31;1m" + s + "\x1b[0m"
	}
	return s
}

func containsFlag(flags []string, flag string) bool {
	for i := 0; i < len(flags); i++ {
		if flags[i] == flag {
			return true
		}
	}
	return false
}

func containsFlagWithPrefix(flags []string, prefix string) bool {
	for _, f := range flags {
		if strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

func colorForValue(val string) string {
	// deterministic color from hash of value
	colors := []string{"31", "32", "33", "34", "35", "36"} // red, green, yellow, blue, magenta, cyan
	h := 0
	for i := 0; i < len(val); i++ {
		h = int(val[i]) + (h << 6) + (h << 16) - h
	}
	idx := (h & 0x7fffffff) % len(colors)
	return "\x1b[" + colors[idx] + ";1m"
}

func printLabelSummary(w *os.File, opts CLIOptions, matched []matchedRef) {
	key := opts.GroupByLabel
	groups := map[string]int{}
	for _, m := range matched {
		if m.labels == nil {
			continue
		}
		val := m.labels[key]
		groups[val] = groups[val] + 1
	}
	// Print summary to stderr so table output remains clean when piped
	fmt.Fprintf(w, "Grouping by label %s:\n", key)
	for val, count := range groups {
		labelText := val
		if labelText == "" {
			labelText = "(none)"
		}
		if opts.ColorizeLabels && !opts.NoColor {
			c := colorForValue(labelText)
			fmt.Fprintf(w, "%s%s\x1b[0m → %d\n", c, labelText, count)
		} else {
			fmt.Fprintf(w, "%s → %d\n", labelText, count)
		}
	}
	fmt.Fprintf(w, "Added -L %s to kubectl output.\n", key)
}

func previewAsList(opts CLIOptions, matched []matchedRef) {
	// Columnar list: single-ns => NAME; all-ns => NAMESPACE\tRESOURCE/NAME (bright red)
	fmt.Printf("About to delete %d %s:\n", len(matched), opts.Resource)
	for _, m := range matched {
		ns := m.ns
		if ns == "" {
			ns = opts.Namespace
		}
		if ns == "" {
			ns = "(cluster-scope)"
		}
		var entry string
		if opts.AllNamespaces {
			entry = fmt.Sprintf("%s\t%s/%s", ns, opts.Resource, m.name)
		} else {
			entry = m.name
		}
		fmt.Println(colorize(entry, true, opts.NoColor))
	}
}

func previewAsTable(runner Runner, opts CLIOptions, matched []matchedRef) error {
	// The preview is a plain get, which rejects delete flags such as --force
	opts.FinalFlags, opts.ExtraFinal = nil, nil
	return runMatched(runner, "get", opts, matched)
}
