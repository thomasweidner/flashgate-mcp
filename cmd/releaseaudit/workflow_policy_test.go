package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
	"go.yaml.in/yaml/v3"
)

const (
	workflowDir    = ".github/workflows/"
	maxPolicyInput = 256 << 10
	policyCommand  = "go test -mod=vendor -count=1 ./cmd/releaseaudit -run '^TestWorkflowDependencyPolicy$'"
)

type workflowPolicy struct {
	Version       int
	References    map[string]map[string]string // GitHub source and full SHA to release.
	Containers    []string                     // Reviewed registry/image@sha256 references.
	Documents     map[string]string            // Execution documents, including local composites.
	TDQSLock      string
	CIEnvironment map[string]string // Reviewed toolchain URLs and package digests.
}

var (
	actionSource   = regexp.MustCompile("^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*$")
	actionCommit   = regexp.MustCompile("^[0-9a-f]{40}$")
	actionRelease  = regexp.MustCompile("^v[0-9]+[.][0-9]+[.][0-9]+$")
	imageDigest    = regexp.MustCompile("^[a-z0-9.-]+(?::[0-9]+)?/[a-z0-9._/-]+@sha256:[0-9a-f]{64}$")
	goPatchVersion = regexp.MustCompile("^[0-9]+[.][0-9]+[.][0-9]+$")
)

var workflowPowerShellKeys = [...]string{
	"POWERSHELL_WINDOWS_URI", "POWERSHELL_WINDOWS_SHA256", "POWERSHELL_LINUX_URI", "POWERSHELL_LINUX_SHA256",
	"POWERSHELL_WINDOWS_ARM64_URI", "POWERSHELL_WINDOWS_ARM64_SHA256",
	"POWERSHELL_LINUX_ARM64_URI", "POWERSHELL_LINUX_ARM64_SHA256",
}

func readPolicyInput(root *os.Root, name string) ([]byte, error) {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:@") {
		return nil, errors.New("invalid policy input path")
	}
	parts := strings.Split(name, "/")
	for i := range parts {
		prefix := strings.Join(parts[:i+1], "/")
		info, err := root.Lstat(prefix)
		if err != nil {
			return nil, err
		}
		if i < len(parts)-1 && info.Mode().Type() != fs.ModeDir ||
			i == len(parts)-1 && !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not an ordinary repository path", prefix)
		}
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("expected an ordinary policy input file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxPolicyInput+1))
	if len(data) > maxPolicyInput {
		return nil, errors.New("policy input exceeds size limit")
	}
	return data, err
}

func workflowDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func loadWorkflowPolicy(root *os.Root) (workflowPolicy, error) {
	var policy workflowPolicy
	data, err := readPolicyInput(root, ".github/workflow-policy.json")
	if err != nil {
		return policy, err
	}
	if err := strictjson.Validate(data, strictjson.Limits{Bytes: maxPolicyInput, Depth: 12, Tokens: 8192}); err != nil {
		return policy, fmt.Errorf("workflow policy JSON: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil ||
		policy.Version != 1 || len(policy.References) == 0 || len(policy.CIEnvironment) != len(workflowPowerShellKeys) {
		return policy, errors.New("invalid or incomplete workflow policy")
	}
	return policy, nil
}

func workflowYAMLValue(node *yaml.Node, depth int) (any, error) {
	if depth > 32 || node.Anchor != "" || node.Alias != nil || node.Style&yaml.TaggedStyle != 0 {
		return nil, errors.New("unsupported YAML nesting, anchor, alias or explicit tag")
	}
	switch node.Kind {
	case yaml.MappingNode:
		out := make(map[string]any, len(node.Content)/2)
		names := make(map[string]bool, len(node.Content)/2)
		for index := 0; index < len(node.Content); index += 2 {
			key := node.Content[index]
			fold := strings.ToLower(key.Value)
			if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || key.Value == "<<" ||
				key.Anchor != "" || key.Style&yaml.TaggedStyle != 0 || names[fold] {
				return nil, fmt.Errorf("unsupported or duplicate YAML key at line %d", key.Line)
			}
			names[fold] = true
			value, err := workflowYAMLValue(node.Content[index+1], depth+1)
			if err != nil {
				return nil, err
			}
			out[key.Value] = value
		}
		return out, nil
	case yaml.SequenceNode:
		out := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			value, err := workflowYAMLValue(child, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		return out, nil
	case yaml.ScalarNode:
		switch node.Tag {
		case "!!str":
			return node.Value, nil
		case "!!null", "!!bool", "!!int", "!!float":
			return struct{ Tag, Text string }{node.Tag, node.Value}, nil
		}
	}
	return nil, fmt.Errorf("unsupported YAML value at line %d", node.Line)
}

func parseWorkflowPolicyYAML(data []byte) (*yaml.Node, string, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var document, trailing yaml.Node
	if err := decoder.Decode(&document); err != nil || len(document.Content) != 1 {
		return nil, "", errors.New("invalid workflow YAML")
	}
	if decoder.Decode(&trailing) != io.EOF || document.Content[0].Kind != yaml.MappingNode {
		return nil, "", errors.New("expected exactly one YAML mapping document")
	}
	node := document.Content[0]
	value, err := workflowYAMLValue(node, 0)
	if err != nil {
		return nil, "", err
	}
	normalized, err := json.Marshal(value)
	return node, workflowDigest(normalized), err
}

func workflowField(node *yaml.Node, name string) *yaml.Node {
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == name {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func workflowScalar(node *yaml.Node) string {
	if node != nil && node.Kind == yaml.ScalarNode {
		return node.Value
	}
	return ""
}

func checkWorkflowPermissions(node *yaml.Node, publish bool) error {
	if node == nil || node.Kind != yaml.MappingNode {
		return errors.New("permissions must be an explicit least-privilege mapping")
	}
	if publish {
		if len(node.Content) == 4 && workflowScalar(workflowField(node, "contents")) == "write" &&
			workflowScalar(workflowField(node, "actions")) == "read" {
			return nil
		}
		return errors.New("the publication job requires exactly contents: write and actions: read")
	}
	if len(node.Content) == 0 || len(node.Content) == 2 && workflowScalar(workflowField(node, "contents")) == "read" {
		return nil
	}
	return errors.New("permissions exceed the read-only workflow policy")
}

type workflowCheck struct {
	root         *os.Root
	policy       workflowPolicy
	goVersion    string
	active, done map[string]bool
	drift        []error
}

func (check *workflowCheck) visit(name string, composite bool) error {
	if check.active[name] {
		return fmt.Errorf("%s: cycle in local execution references", name)
	}
	if check.done[name] {
		return nil
	}
	if len(check.done)+len(check.active) >= 64 {
		return errors.New("too many workflow policy documents")
	}
	check.active[name] = true
	defer delete(check.active, name)
	data, err := readPolicyInput(check.root, name)
	if err != nil {
		return err
	}
	node, digest, err := parseWorkflowPolicyYAML(data)
	if err == nil {
		if composite {
			runs := workflowField(node, "runs")
			if workflowScalar(workflowField(runs, "using")) != "composite" {
				return fmt.Errorf("%s: only composite local actions are supported", name)
			}
			err = check.steps(node, workflowField(runs, "steps"), false)
		} else {
			err = check.jobs(name, node)
		}
	}
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if check.policy.Documents[name] != digest {
		check.drift = append(check.drift, fmt.Errorf("%s: unreviewed workflow document identity (observed %s)", name, digest))
	}
	check.done[name] = true
	return nil
}

func (check *workflowCheck) jobs(name string, workflow *yaml.Node) error {
	if err := checkWorkflowPermissions(workflowField(workflow, "permissions"), false); err != nil {
		return err
	}
	jobs := workflowField(workflow, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode || len(jobs.Content) == 0 {
		return errors.New("jobs mapping required")
	}
	for i := 0; i < len(jobs.Content); i += 2 {
		id, job := jobs.Content[i].Value, jobs.Content[i+1]
		if err := check.job(workflow, job, name == workflowDir+"publish-prerelease.yml" && id == "publish"); err != nil {
			return fmt.Errorf("job %s: %w", id, err)
		}
	}
	if name == workflowDir+"ci.yml" {
		return check.checkCI(workflow, workflowField(jobs, "project-quality"))
	}
	return nil
}

func (check *workflowCheck) job(workflow, job *yaml.Node, publish bool) error {
	if permissions := workflowField(job, "permissions"); permissions != nil || publish {
		if err := checkWorkflowPermissions(permissions, publish); err != nil {
			return err
		}
	}
	if use := workflowField(job, "uses"); use != nil {
		if workflowField(job, "steps") != nil || workflowScalar(workflowField(job, "secrets")) == "inherit" {
			return errors.New("unsupported reusable workflow job")
		}
		return check.reference(use, true)
	}
	if container := workflowField(job, "container"); container != nil {
		if err := check.checkImage(container); err != nil {
			return err
		}
	}
	if services := workflowField(job, "services"); services != nil {
		if services.Kind != yaml.MappingNode {
			return errors.New("services mapping required")
		}
		for i := 1; i < len(services.Content); i += 2 {
			if err := check.checkImage(services.Content[i]); err != nil {
				return err
			}
		}
	}
	return check.steps(workflow, workflowField(job, "steps"), publish)
}

func (check *workflowCheck) checkImage(node *yaml.Node) error {
	image := workflowScalar(node)
	if node.Kind == yaml.MappingNode {
		image = workflowScalar(workflowField(node, "image"))
	}
	if !imageDigest.MatchString(image) || !slices.Contains(check.policy.Containers, image) {
		return errors.New("container requires a reviewed registry and immutable digest")
	}
	return nil
}

func (check *workflowCheck) steps(workflow, steps *yaml.Node, publish bool) error {
	if steps == nil || steps.Kind != yaml.SequenceNode || len(steps.Content) == 0 {
		return errors.New("steps sequence required")
	}
	for _, step := range steps.Content {
		use, run := workflowField(step, "uses"), workflowField(step, "run")
		if (use == nil) == (run == nil) || run != nil && (run.Tag != "!!str" || run.Value == "") {
			return errors.New("step requires exactly one supported uses or run")
		}
		if use == nil {
			continue
		}
		if err := check.reference(use, false); err != nil {
			return err
		}
		with := workflowField(step, "with")
		source, _, _ := strings.Cut(use.Value, "@")
		switch source {
		case "actions/checkout":
			value := workflowField(with, "persist-credentials")
			if value == nil || value.Tag != "!!bool" || value.Value != "false" {
				return errors.New("checkout must explicitly disable persisted credentials")
			}
		case "actions/setup-go":
			if workflowScalar(workflowField(workflowField(workflow, "env"), "GOTOOLCHAIN")) != "local" {
				return errors.New("setup-go requires GOTOOLCHAIN: local")
			}
			version, file := workflowField(with, "go-version"), workflowField(with, "go-version-file")
			latest := workflowField(with, "check-latest")
			if (version == nil) == (file == nil) || version != nil && workflowScalar(version) != check.goVersion ||
				file != nil && workflowScalar(file) != "go.mod" && !(publish && workflowScalar(file) == "publisher/go.mod") ||
				latest != nil && workflowScalar(latest) != "false" {
				return errors.New("setup-go must use the exact module toolchain")
			}
		}
	}
	return nil
}

func (check *workflowCheck) reference(node *yaml.Node, workflow bool) error {
	ref := workflowScalar(node)
	if node.Tag != "!!str" {
		return errors.New("uses must be a literal string")
	}
	if name, ok := strings.CutPrefix(ref, "./"); ok {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:@") {
			return errors.New("invalid repository-local execution path")
		}
		if workflow {
			if path.Dir(name)+"/" != workflowDir || !workflowFileName(name) {
				return errors.New("local reusable workflow must be an active workflow file")
			}
			return check.visit(name, false)
		}
		yml, yamlPath := path.Join(name, "action.yml"), path.Join(name, "action.yaml")
		_, first := check.root.Lstat(yml)
		_, second := check.root.Lstat(yamlPath)
		switch {
		case first == nil && errors.Is(second, fs.ErrNotExist):
			return check.visit(yml, true)
		case second == nil && errors.Is(first, fs.ErrNotExist):
			return check.visit(yamlPath, true)
		default:
			return errors.New("local action requires one unambiguous action manifest")
		}
	}
	if image, ok := strings.CutPrefix(ref, "docker://"); ok && !workflow {
		return check.checkImage(&yaml.Node{Kind: yaml.ScalarNode, Value: image})
	}
	source, pin, ok := strings.Cut(ref, "@")
	if !ok || !actionSource.MatchString(source) || !actionCommit.MatchString(pin) {
		return fmt.Errorf("uses at line %d requires an exact upstream source and full commit SHA", node.Line)
	}
	parts := strings.SplitN(source, "/", 3)
	isWorkflow := len(parts) == 3 && path.Dir(parts[2])+"/" == workflowDir && workflowFileName(parts[2])
	if isWorkflow != workflow {
		return errors.New("step and reusable workflow reference kinds do not match")
	}
	release := check.policy.References[source][pin]
	if !actionRelease.MatchString(release) || strings.TrimSpace(strings.TrimPrefix(node.LineComment, "#")) != release {
		return fmt.Errorf("uses at line %d has an unreviewed source, pin or release", node.Line)
	}
	return nil
}

func workflowFileName(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return ext == ".yml" || ext == ".yaml"
}

func (check *workflowCheck) checkCI(workflow, quality *yaml.Node) error {
	env := workflowField(workflow, "env")
	if len(check.policy.CIEnvironment) != len(workflowPowerShellKeys) {
		return errors.New("PowerShell policy must bind the exact native package fields")
	}
	for _, name := range workflowPowerShellKeys {
		if value := check.policy.CIEnvironment[name]; value == "" || workflowScalar(workflowField(env, name)) != value {
			return fmt.Errorf("%s: PowerShell package identity differs from reviewed policy", name)
		}
	}
	events := workflowField(workflow, "on")
	steps := workflowField(quality, "steps")
	if workflowField(events, "push") == nil || workflowField(events, "pull_request") == nil ||
		workflowField(quality, "if") != nil || workflowField(quality, "continue-on-error") != nil ||
		steps == nil || steps.Kind != yaml.SequenceNode {
		return errors.New("workflow policy requires the blocking project-quality job on push and pull request")
	}
	matches := 0
	for _, step := range steps.Content {
		if workflowScalar(workflowField(step, "run")) == policyCommand {
			if workflowField(step, "if") != nil || workflowField(step, "continue-on-error") != nil ||
				workflowField(step, "working-directory") != nil || workflowScalar(workflowField(step, "shell")) != "bash" {
				return errors.New("workflow dependency gate must run unconditionally from the repository root")
			}
			matches++
		}
	}
	if matches != 1 {
		return errors.New("workflow dependency gate must run exactly once in project-quality")
	}
	return nil
}

func verifyWorkflowDependencies(root *os.Root, policy workflowPolicy) error {
	check := workflowCheck{root: root, policy: policy, active: map[string]bool{}, done: map[string]bool{}}
	module, err := readPolicyInput(root, "go.mod")
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(module), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" && goPatchVersion.MatchString(fields[1]) {
			check.goVersion = fields[1]
		}
	}
	if check.goVersion == "" {
		return errors.New("go.mod must bind an exact Go patch")
	}
	lock, err := readPolicyInput(root, "scripts/tdqs-requirements-windows.txt")
	if err != nil {
		return err
	}
	if workflowDigest(bytes.ReplaceAll(lock, []byte("\r\n"), []byte("\n"))) != policy.TDQSLock {
		return errors.New("TDQS wheel lock identity differs from reviewed policy")
	}
	dir, err := root.Lstat(strings.TrimSuffix(workflowDir, "/"))
	if err != nil || dir.Mode().Type() != fs.ModeDir {
		return errors.New("workflow directory must be an ordinary directory")
	}
	entries, err := fs.ReadDir(root.FS(), strings.TrimSuffix(workflowDir, "/"))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if workflowFileName(entry.Name()) {
			if err := check.visit(workflowDir+entry.Name(), false); err != nil {
				return err
			}
		}
	}
	if !check.done[workflowDir+"ci.yml"] {
		return errors.New("CI workflow with its blocking policy gate is missing")
	}
	if len(check.done) != len(policy.Documents) && len(check.drift) == 0 {
		return errors.New("reviewed workflow policy contains an unused document identity")
	}
	return errors.Join(check.drift...)
}

func TestWorkflowDependencyPolicy(t *testing.T) {
	root, err := os.OpenRoot("../..")
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	policy, err := loadWorkflowPolicy(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyWorkflowDependencies(root, policy); err != nil {
		t.Fatal(err)
	}
}
