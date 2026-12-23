package main

// Publication consumes the existing candidate and supply-chain authorities.
// It never builds, repacks, repairs evidence, creates tags or replaces assets.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thomasweidner/flashgate-mcp/internal/strictjson"
)

const (
	publicationRepository      = "thomasweidner/flashgate-mcp"
	publicationAuthorizationV1 = "flashgate-publication-authorization/v1"
	publicationAuthorizationV2 = "flashgate-publication-authorization/v2"
	publicationAuthorizationV3 = "flashgate-publication-authorization/v3"
	publishPrereleaseAction    = "CREATE_DRAFT_UPLOAD_READBACK_PUBLISH_PRERELEASE"
	publishRegularLatestAction = "CREATE_DRAFT_UPLOAD_READBACK_PUBLISH_REGULAR_LATEST"
	reclassifyRegularAction    = "RECLASSIFY_UNCHANGED_PRERELEASE_AS_REGULAR_LATEST"
)

var publicationApprovalPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)

// This document is an external human authorization assertion, not a credential
// or a machine attestation. Its digest must arrive through a trusted channel.
type publicationAuthorization struct {
	Schema              string          `json:"schema"`
	Action              string          `json:"action"`
	Repository          string          `json:"repository"`
	Version             string          `json:"version"`
	SourceCommit        string          `json:"sourceCommit"`
	ManifestSHA256      string          `json:"manifestSha256"`
	IndexSHA256         string          `json:"indexSha256"`
	ChangelogSHA256     string          `json:"changelogSha256"`
	NotesSHA256         string          `json:"notesSha256"`
	AssetsSHA256        string          `json:"assetsSha256"`
	CandidateRunID      int64           `json:"candidateRunId"`
	CandidateRunAttempt int64           `json:"candidateRunAttempt"`
	EvidenceArtifactID  int64           `json:"evidenceArtifactId"`
	EvidenceOrigin      string          `json:"evidenceOrigin"`
	PreState            string          `json:"preState"`
	ExpectedLatestID    json.RawMessage `json:"expectedLatestId,omitempty"`
	OriginalApproval    string          `json:"originalApproval"`
	LifecycleSHA256     string          `json:"lifecycleSha256,omitempty"`
	ExistingReleaseID   int64           `json:"existingReleaseId,omitempty"`
	OriginalArtifactID  int64           `json:"originalEvidenceArtifactId,omitempty"`
}

type publicationAsset struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type publicationPlan struct {
	Schema              string                   `json:"schema"`
	Authorization       publicationAuthorization `json:"authorization"`
	AuthorizationSHA256 string                   `json:"authorizationSha256"`
	Tag                 string                   `json:"tag"`
	Notes               string                   `json:"notes"`
	Assets              []publicationAsset       `json:"assets"`
}

func strictPublicationBytes(data []byte, target any) error {
	if err := strictjson.Validate(data, strictjson.Limits{Bytes: 1 << 20}); err != nil {
		return err
	}
	if err := jsonv2.Unmarshal(data, target, jsonv2.RejectUnknownMembers(true)); err != nil {
		return errors.New("invalid publication document fields")
	}
	return nil
}

func (a publicationAuthorization) regularLatest() bool {
	return (a.Schema == publicationAuthorizationV2 || a.Schema == publicationAuthorizationV3) && a.Action == publishRegularLatestAction
}

func (a publicationAuthorization) reclassification() bool {
	return a.Schema == publicationAuthorizationV3 && a.Action == reclassifyRegularAction
}

func (a publicationAuthorization) matchesLatestPrestate(id int64) bool {
	return !a.regularLatest() || string(a.ExpectedLatestID) == strconv.FormatInt(id, 10)
}

func (a publicationAuthorization) title() string {
	if a.regularLatest() || a.reclassification() {
		return "FlashGate MCP v" + a.Version
	}
	return "FlashGate MCP " + a.Version
}

func readPublicationAuthorization(name, anchor string) (publicationAuthorization, error) {
	var auth publicationAuthorization
	root, err := supplyOpen(filepath.Dir(name))
	if err != nil {
		return auth, err
	}
	defer root.Close()
	data, err := supplyRead(root, filepath.Base(name))
	if err != nil {
		return auth, err
	}
	if !hashPattern.MatchString(anchor) || supplyDigest(data) != anchor {
		return auth, errors.New("external authorization digest mismatch")
	}
	if err := strictPublicationBytes(data, &auth); err != nil {
		return auth, err
	}
	return auth, validatePublicationAuthorization(auth)
}

func validatePublicationAuthorization(a publicationAuthorization) error {
	isPrerelease := a.Action == publishPrereleaseAction && (a.Schema == publicationAuthorizationV1 || a.Schema == publicationAuthorizationV2 || a.Schema == publicationAuthorizationV3)
	reclassification := a.reclassification()
	if (!isPrerelease && !a.regularLatest() && !reclassification) || a.Repository != publicationRepository ||
		(reclassification && (a.PreState != "EXACT_PUBLIC_PRERELEASE" || a.ExistingReleaseID < 1)) ||
		(!reclassification && (a.PreState != "RELEASE_ABSENT" || a.ExistingReleaseID != 0)) {
		return errors.New("publication authorization action/repository/prestate mismatch")
	}
	if err := validateCandidateIdentity(a.Version, a.SourceCommit); err != nil {
		return err
	}
	if (a.Schema == publicationAuthorizationV3 && !hashPattern.MatchString(a.LifecycleSHA256)) ||
		(a.Schema != publicationAuthorizationV3 && a.LifecycleSHA256 != "") {
		return errors.New("publication authorization lifecycle digest mismatch")
	}
	if a.Schema == publicationAuthorizationV1 && !strings.HasPrefix(a.Version, "0.") && !strings.HasPrefix(a.Version, "1.0.0-") {
		return errors.New("version outside legacy prerelease authorization scope")
	}
	withoutBuild, _, _ := strings.Cut(a.Version, "+")
	if (a.regularLatest() || reclassification) && strings.Contains(withoutBuild, "-") {
		return errors.New("SemVer prerelease cannot be published as regular Latest")
	}
	if a.regularLatest() || reclassification {
		id, err := strconv.ParseInt(string(a.ExpectedLatestID), 10, 64)
		if err != nil || id < 0 || string(a.ExpectedLatestID) != strconv.FormatInt(id, 10) {
			return errors.New("regular Latest authorization requires expectedLatestId as a nonnegative decimal integer")
		}
	} else if a.ExpectedLatestID != nil {
		return errors.New("prerelease authorization must omit expectedLatestId")
	}
	for _, h := range []string{a.ManifestSHA256, a.IndexSHA256, a.ChangelogSHA256, a.NotesSHA256, a.AssetsSHA256} {
		if !hashPattern.MatchString(h) {
			return errors.New("external publication digest anchors required")
		}
	}
	if (a.EvidenceOrigin != "ACTIONS_ARTIFACT" && a.EvidenceOrigin != "BOUND_LOCAL_COPY") || a.CandidateRunID < 1 || a.CandidateRunAttempt < 1 || a.EvidenceArtifactID < 1 || !publicationApprovalPattern.MatchString(a.OriginalApproval) {
		return errors.New("bound Actions evidence and original approval reference required")
	}
	if a.Schema == publicationAuthorizationV3 && a.EvidenceOrigin == "BOUND_LOCAL_COPY" {
		if a.OriginalArtifactID < 1 || a.OriginalArtifactID == a.EvidenceArtifactID {
			return errors.New("retained lifecycle evidence requires the original reviewed artifact ID")
		}
	} else if a.OriginalArtifactID != 0 {
		return errors.New("original artifact ID must be omitted without a retained lifecycle copy")
	}
	r := leakReport{}
	scanBytes("approval reference", []byte(a.OriginalApproval), nil, &r)
	if len(r.Findings) != 0 {
		return errors.New("unsafe approval reference")
	}
	return nil
}

func publicationGit(root string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	var output publicationGitOutput
	cmd.Stdout = &output
	err := cmd.Run()
	if err != nil {
		return nil, errors.New("publication source Git read failed")
	}
	return output.buffer.Bytes(), nil
}

type publicationGitOutput struct{ buffer bytes.Buffer }

func (b *publicationGitOutput) Write(data []byte) (int, error) {
	if len(data) > maximumChangelogSize-b.buffer.Len() {
		return 0, errors.New("Git source read exceeds bound")
	}
	return b.buffer.Write(data)
}

func publicationSource(root string, a publicationAuthorization) (string, error) {
	return publicationSourceWithGit(root, a, publicationGit)
}

func publicationSourceWithGit(root string, a publicationAuthorization, git func(string, ...string) ([]byte, error)) (string, error) {
	for _, check := range []struct {
		args     []string
		expected string
	}{
		{[]string{"rev-parse", "HEAD"}, a.SourceCommit},
		{[]string{"rev-parse", "refs/tags/v" + a.Version + "^{commit}"}, a.SourceCommit},
		{[]string{"status", "--porcelain=v1", "--untracked-files=all"}, ""},
		{[]string{"remote", "get-url", "origin"}, projectURI},
	} {
		data, err := git(root, check.args...)
		observed := strings.TrimSpace(string(data))
		if check.args[0] == "remote" {
			observed = strings.TrimSuffix(observed, ".git")
		}
		if err != nil || observed != check.expected {
			return "", errors.New("clean source/commit/tag/origin parity required")
		}
	}
	source, err := supplyOpen(root)
	if err != nil {
		return "", err
	}
	defer source.Close()
	inputs := map[string][]byte{}
	for _, name := range []string{"VERSION", "CHANGELOG.md"} {
		size, err := git(root, "cat-file", "-s", a.SourceCommit+":"+name)
		if err != nil {
			return "", err
		}
		n, err := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
		if err != nil || n < 1 || n > maximumChangelogSize {
			return "", errors.New("committed release source size invalid")
		}
		committed, err := git(root, "show", a.SourceCommit+":"+name)
		if err != nil {
			return "", err
		}
		actual, err := supplyRead(source, name)
		if err != nil || !bytes.Equal(bytes.ReplaceAll(actual, []byte("\r\n"), []byte("\n")), bytes.ReplaceAll(committed, []byte("\r\n"), []byte("\n"))) {
			return "", errors.New("release source changed after freeze")
		}
		inputs[name] = committed
	}
	return publicationNotes(inputs["VERSION"], inputs["CHANGELOG.md"], a)
}

func publicationNotes(value, changelog []byte, a publicationAuthorization) (string, error) {
	if string(value) != a.Version+"\n" && string(value) != a.Version {
		return "", errors.New("committed VERSION mismatch")
	}
	if supplyDigest(changelog) != a.ChangelogSHA256 {
		return "", errors.New("frozen CHANGELOG digest mismatch")
	}
	if !utf8.Valid(changelog) || bytes.HasPrefix(changelog, []byte{0xef, 0xbb, 0xbf}) || len(changelog) > maximumChangelogSize {
		return "", errors.New("invalid changelog encoding/size")
	}
	_, notes, err := auditChangelog(string(changelog), a.Version, true, false)
	if err != nil {
		return "", err
	}
	if supplyDigest([]byte(notes)) != a.NotesSHA256 {
		return "", errors.New("frozen release notes digest mismatch")
	}
	leaks := leakReport{}
	scanBytes("release notes", []byte(notes), nil, &leaks)
	if len(leaks.Findings) != 0 {
		return "", errors.New("release notes leak detected")
	}
	return notes, nil
}

func publicationEvidenceAssets(dir string) ([]publicationAsset, error) {
	root, err := supplyOpen(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var assets []publicationAsset
	names := map[string]bool{}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		publicName := name
		if strings.HasPrefix(name, "candidate/") {
			publicName = strings.TrimPrefix(name, "candidate/")
		}
		if strings.Contains(publicName, "/") {
			publicName = "evidence--" + strings.ReplaceAll(publicName, "/", "--")
		}
		key := strings.ToLower(publicName)
		if names[key] || key == "publication-manifest.json" {
			return errors.New("publication asset name collision")
		}
		names[key] = true
		limit := int64(maximumSupplyMetadataSize)
		if strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz") {
			limit = maximumSupplyArchiveSize
		}
		file, err := supplyRegularOpen(root, name, limit)
		if err != nil {
			return err
		}
		info, err := file.Stat()
		if err != nil {
			return errors.Join(err, file.Close())
		}
		digest, n, err := publicationHash(file, limit)
		if err != nil || n != info.Size() {
			return errors.Join(errors.New("publication asset read failed"), err)
		}
		assets = append(assets, publicationAsset{publicName, name, n, digest})
		return nil
	})
	sort.Slice(assets, func(i, j int) bool { return assets[i].Name < assets[j].Name })
	return assets, err
}

// Own and close every read stream, including failed remote readbacks.
func publicationHash(reader io.ReadCloser, maximum int64) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(reader, maximum+1))
	err = errors.Join(err, reader.Close())
	if n > maximum {
		err = errors.Join(err, errors.New("publication stream exceeds bound"))
	}
	return fmt.Sprintf("%x", h.Sum(nil)), n, err
}

type publicationTransfer struct {
	mu     sync.Mutex
	reader io.LimitedReader
	digest hash.Hash
}

func newPublicationTransfer(reader io.Reader, size int64) *publicationTransfer {
	digest := sha256.New()
	return &publicationTransfer{reader: io.LimitedReader{R: io.TeeReader(reader, digest), N: size}, digest: digest}
}

func (s *publicationTransfer) Read(data []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reader.Read(data)
}

func (s *publicationTransfer) finish(expected string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	complete := s.reader.N == 0
	// Stop further transport reads before the caller closes the source handle.
	s.reader.N = 0
	return complete && fmt.Sprintf("%x", s.digest.Sum(nil)) == expected
}

func preparePublication(root, dir string, a publicationAuthorization, anchor string) (publicationPlan, error) {
	return preparePublicationWithSource(root, dir, a, anchor, publicationSource)
}

func verifiedPublicationAssets(dir, version, commit, manifestHash, indexHash string) ([]publicationAsset, error) {
	if err := verifySupply(dir, version, commit, manifestHash, indexHash, nil); err != nil {
		return nil, err
	}
	return publicationAssets(dir, manifestHash)
}

func preparePublicationWithSource(root, dir string, a publicationAuthorization, anchor string, source func(string, publicationAuthorization) (string, error)) (publicationPlan, error) {
	plan := publicationPlan{Schema: "flashgate-publication-manifest/v1", Authorization: a, AuthorizationSHA256: anchor, Tag: "v" + a.Version}
	if err := validatePublicationAuthorization(a); err != nil {
		return plan, err
	}
	if !hashPattern.MatchString(anchor) {
		return plan, errors.New("external authorization anchor required")
	}
	assets, err := verifiedPublicationAssets(dir, a.Version, a.SourceCommit, a.ManifestSHA256, a.IndexSHA256)
	if err != nil {
		return plan, err
	}
	notes, err := source(root, a)
	if err != nil {
		return plan, err
	}
	plan.Notes = notes
	plan.Assets = assets
	data, err := supplyJSON(plan.Assets)
	if err != nil || supplyDigest(data) != a.AssetsSHA256 {
		return plan, errors.New("externally authorized asset inventory mismatch")
	}
	return plan, nil
}

type remotePublicationAsset struct {
	ID     int64
	Name   string
	Size   int64
	State  string
	Digest string
}
type remotePublicationRelease struct {
	ID                      int64
	Tag, Target, Name, Body string
	Draft, Prerelease       bool
	PublishedAt             string
	Assets                  []remotePublicationAsset
}
type remotePublicationState struct {
	TagCommit string
	Release   *remotePublicationRelease
	LatestID  int64
}

type publicationReadProvider interface {
	Inspect(context.Context, publicationPlan) (remotePublicationState, error)
	InspectRelease(context.Context, publicationPlan, int64) (remotePublicationState, error)
	ReadAsset(context.Context, int64) (io.ReadCloser, error)
	ReadPublicAsset(context.Context, publicationPlan, publicationAsset) (io.ReadCloser, error)
}

type publicationProvider interface {
	publicationReadProvider
	CreateDraft(context.Context, publicationPlan) (int64, error)
	Upload(context.Context, int64, publicationAsset, io.Reader) error
	Publish(context.Context, int64, publicationPlan) error
}

type publicationLatestProvider interface {
	publicationProvider
	LatestReleaseID(context.Context) (int64, error)
}

func verifyPublicationLatestPrestate(ctx context.Context, p publicationLatestProvider, a publicationAuthorization) error {
	if !a.regularLatest() {
		return nil
	}
	id, err := p.LatestReleaseID(ctx)
	if err != nil {
		return errors.New("Latest release prestate unavailable")
	}
	if !a.matchesLatestPrestate(id) {
		return errors.New("RELEASE_LATEST_PRESTATE")
	}
	return nil
}

// Only these scalar values may cross the download diagnostic boundary.
// Never retain a response, URL, header, body or wrapped transport error here.
type publicationDownloadHTTPError struct {
	statusCode int
	redirected bool
}

// Upload failures expose only their numeric HTTP status to the execution path.
// Provider text and errors joined while closing a source file remain private.
type publicationUploadHTTPError struct {
	statusCode int
}

func (e *publicationUploadHTTPError) Error() string {
	return fmt.Sprintf("asset transfer failed or ambiguous (HTTP %d); consumed", e.statusCode)
}

func (e *publicationDownloadHTTPError) Error() string {
	phase := "api_response"
	if e.redirected {
		phase = "redirect_response"
	}
	return fmt.Sprintf("download unavailable (HTTP %d, phase=%s)", e.statusCode, phase)
}

// Parity diagnostics carry only fixed codes, numeric/boolean values and string
// fingerprints. Neither approved nor provider-controlled text crosses stderr.
type publicationParityString struct {
	Length int    `json:"length"`
	SHA256 string `json:"sha256"`
}

func publicationParityFingerprint(value string) publicationParityString {
	return publicationParityString{len(value), supplyDigest([]byte(value))}
}

type publicationParityRelease struct {
	ID         int64                   `json:"id"`
	Tag        publicationParityString `json:"tag"`
	Target     publicationParityString `json:"target"`
	Name       publicationParityString `json:"name"`
	Body       publicationParityString `json:"body"`
	Draft      bool                    `json:"draft"`
	Prerelease bool                    `json:"prerelease"`
	AssetCount int                     `json:"assetCount"`
}

func publicationParityReleaseEvidence(r *remotePublicationRelease) *publicationParityRelease {
	if r == nil {
		return nil
	}
	return &publicationParityRelease{r.ID, publicationParityFingerprint(r.Tag), publicationParityFingerprint(r.Target),
		publicationParityFingerprint(r.Name), publicationParityFingerprint(r.Body), r.Draft, r.Prerelease, len(r.Assets)}
}

func publicationParityError(codes []string, state remotePublicationState, plan publicationPlan, id int64, draft bool, assetCount int) error {
	expected := remotePublicationRelease{ID: id, Tag: plan.Tag, Target: plan.Authorization.SourceCommit,
		Name: plan.Authorization.title(), Body: plan.Notes, Draft: draft, Prerelease: !plan.Authorization.regularLatest()}
	expectedEvidence := publicationParityReleaseEvidence(&expected)
	expectedEvidence.AssetCount = assetCount
	// This closed scalar structure cannot fail JSON marshaling. Its encoded size
	// is bounded independently of all input strings and asset inventories.
	data, _ := json.Marshal(struct {
		Codes             []string                  `json:"codes"`
		CreateDraftID     int64                     `json:"createDraftID"`
		ExpectedTagCommit publicationParityString   `json:"expectedTagCommit"`
		ObservedTagCommit publicationParityString   `json:"observedTagCommit"`
		ExpectedRelease   *publicationParityRelease `json:"expectedRelease"`
		ObservedRelease   *publicationParityRelease `json:"observedRelease"`
		LatestID          int64                     `json:"latestID"`
	}{codes, id, publicationParityFingerprint(plan.Authorization.SourceCommit), publicationParityFingerprint(state.TagCommit),
		expectedEvidence, publicationParityReleaseEvidence(state.Release), state.LatestID})
	return fmt.Errorf("remote release parity failed: %s", data)
}

func publicationReadback(ctx context.Context, p publicationProvider, plan publicationPlan, id int64, draft bool, assets []publicationAsset) error {
	_, err := publicationReadbackState(ctx, p, plan, id, draft, assets)
	return err
}

func publicationReadbackState(ctx context.Context, p publicationReadProvider, plan publicationPlan, id int64, draft bool, assets []publicationAsset) (remotePublicationState, error) {
	return publicationReadbackStateWithBytes(ctx, p, plan, id, draft, assets, true)
}

func publicationReadbackStateWithBytes(ctx context.Context, p publicationReadProvider, plan publicationPlan, id int64, draft bool, assets []publicationAsset, verifyBytes bool) (remotePublicationState, error) {
	state, err := p.InspectRelease(ctx, plan, id)
	if err != nil {
		return state, errors.New("provider readback failed")
	}
	r := state.Release
	var codes []string
	check := func(failed bool, code string) {
		if failed {
			codes = append(codes, code)
		}
	}
	check(state.TagCommit != plan.Authorization.SourceCommit, "TAG_COMMIT")
	check(r == nil, "RELEASE_PRESENT")
	regular := plan.Authorization.regularLatest()
	if r != nil {
		check(r.ID != id, "RELEASE_ID")
		check(r.Tag != plan.Tag, "RELEASE_TAG")
		check(r.Target != plan.Authorization.SourceCommit, "RELEASE_TARGET")
		check(r.Name != plan.Authorization.title(), "RELEASE_NAME")
		check(r.Body != plan.Notes, "RELEASE_BODY")
		check(r.Draft != draft, "RELEASE_DRAFT")
		check(r.Prerelease == regular, "RELEASE_PRERELEASE")
	}
	if regular && !draft {
		check(state.LatestID != id, "RELEASE_EXPECTED_LATEST")
	} else {
		check(state.LatestID == id, "RELEASE_NOT_LATEST")
		check(!plan.Authorization.matchesLatestPrestate(state.LatestID), "RELEASE_LATEST_PRESTATE")
	}
	if r != nil {
		check(len(r.Assets) != len(assets), "ASSET_COUNT")
	}
	if len(codes) != 0 {
		return state, publicationParityError(codes, state, plan, id, draft, len(assets))
	}
	if draft && r.PublishedAt != "" {
		return state, errors.New("draft has contradictory publication timestamp")
	}
	if !draft {
		if _, err := time.Parse(time.RFC3339, r.PublishedAt); err != nil {
			return state, errors.New("remote publication timestamp unavailable")
		}
	}
	seen := map[int64]bool{}
	byName := map[string]remotePublicationAsset{}
	for _, asset := range r.Assets {
		if asset.ID < 1 || seen[asset.ID] || byName[asset.Name].ID != 0 || asset.State != "uploaded" {
			return state, errors.New("remote asset conflict")
		}
		seen[asset.ID] = true
		byName[asset.Name] = asset
	}
	for _, expected := range assets {
		actual, ok := byName[expected.Name]
		if !ok || actual.Size != expected.Size || actual.Digest != "sha256:"+expected.SHA256 {
			return state, errors.New("remote asset inventory mismatch")
		}
		if !verifyBytes {
			continue
		}
		stream, err := p.ReadAsset(ctx, actual.ID)
		if err != nil {
			var status *publicationDownloadHTTPError
			if errors.As(err, &status) {
				return state, fmt.Errorf("remote asset readback unavailable: %w", status)
			}
			return state, errors.New("remote asset readback unavailable")
		}
		digest, n, err := publicationHash(stream, expected.Size)
		if err != nil || n != expected.Size || digest != expected.SHA256 {
			return state, errors.New("remote asset byte parity failed")
		}
	}
	return state, nil
}

// A journal is exclusively created before a write. Each intent is fsynced
// before dispatch. No error path retries, rolls back or changes provider.
func publicationJournal(name, planHash, attemptAnchor string) (*os.File, func(string, string, int64) error, error) {
	if err := rejectSymlinkParents(filepath.Dir(name)); err != nil {
		return nil, nil, err
	}
	log, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, nil, errors.New("HOLD: publication attempt already consumed or journal unavailable")
	}
	intent := func(phase, action string, id int64) error {
		data, err := json.Marshal(struct {
			Plan, Phase, Action string
			Authorization       string
			ReleaseID           int64
		}{planHash, phase, action, attemptAnchor, id})
		if err != nil {
			return err
		}
		if _, err := log.Write(append(data, '\n')); err != nil {
			return err
		}
		return log.Sync()
	}
	return log, intent, nil
}

func executePublication(ctx context.Context, p publicationLatestProvider, plan publicationPlan, dir, journal string) (result error) {
	return executePublicationTarget(ctx, p, plan, dir, journal, 0, plan.AuthorizationSHA256)
}

// A positive target is supplied only by a separately bound continuation. The
// original publication manifest is identical in the create and continue paths.
func executePublicationTarget(ctx context.Context, p publicationLatestProvider, plan publicationPlan, dir, journal string, target int64, attemptAnchor string) (result error) {
	return executePublicationAttempt(ctx, p, plan, dir, journal, target, attemptAnchor, nil, nil)
}

func executePublicationAttempt(ctx context.Context, p publicationLatestProvider, plan publicationPlan, dir, journal string, target int64, attemptAnchor string, gates func([]publicationAsset) error, publicDocs func(context.Context, publicationPlan) error) (result error) {
	if err := validatePublicationAuthorization(plan.Authorization); err != nil {
		return err
	}
	if plan.Authorization.reclassification() {
		return errors.New("publication executor cannot perform a metadata reclassification")
	}
	if plan.Authorization.Schema == publicationAuthorizationV3 && (gates == nil || publicDocs == nil) {
		return errors.New("G4: lifecycle recheck is required for a publication attempt")
	}
	if !hashPattern.MatchString(attemptAnchor) || plan.Schema != "flashgate-publication-manifest/v1" || plan.Tag != "v"+plan.Authorization.Version || supplyDigest([]byte(plan.Notes)) != plan.Authorization.NotesSHA256 {
		return errors.New("PREFLIGHT HOLD: publication plan binding mismatch")
	}
	a := plan.Authorization
	assets, err := verifiedPublicationAssets(dir, a.Version, a.SourceCommit, a.ManifestSHA256, a.IndexSHA256)
	if err != nil {
		return fmt.Errorf("PREFLIGHT HOLD: %w", err)
	}
	encodedAssets, err := supplyJSON(assets)
	if err != nil || supplyDigest(encodedAssets) != a.AssetsSHA256 || !reflect.DeepEqual(assets, plan.Assets) {
		return errors.New("PREFLIGHT HOLD: frozen asset inventory changed")
	}
	root, err := supplyOpen(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if target == 0 {
		state, err := p.Inspect(ctx, plan)
		if err != nil || state.TagCommit != plan.Authorization.SourceCommit || state.Release != nil {
			return errors.New("PREFLIGHT HOLD: tag/release prestate conflict or unavailable")
		}
		if !a.matchesLatestPrestate(state.LatestID) {
			return errors.New("PREFLIGHT HOLD: RELEASE_LATEST_PRESTATE")
		}
	} else {
		if target < 1 {
			return errors.New("PREFLIGHT HOLD: positive continuation release ID required")
		}
		if err := publicationReadback(ctx, p, plan, target, true, nil); err != nil {
			return fmt.Errorf("PREFLIGHT HOLD empty draft: %w", err)
		}
	}
	if gates != nil {
		if err := gates(assets); err != nil {
			return err
		}
	}
	manifest, err := supplyJSON(plan)
	if err != nil {
		return err
	}
	planHash := supplyDigest(manifest)
	log, intent, err := publicationJournal(journal, planHash, attemptAnchor)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, log.Close()) }()
	if gates != nil {
		if err := intent("READY_FOR_PUBLICATION", "VERIFIED_RELEASE_GATES", target); err != nil {
			return err
		}
	}
	id := target
	if target == 0 {
		if err := verifyPublicationLatestPrestate(ctx, p, a); err != nil {
			return fmt.Errorf("HOLD before draft creation: %w", err)
		}
		if err := intent("DRAFT_STAGING", "CREATE_ONCE", 0); err != nil {
			return err
		}
		id, err = p.CreateDraft(ctx, plan)
		if err != nil || id < 1 {
			return errors.New("HOLD: draft write failed or ambiguous; read-only reconciliation required")
		}
	} else if err := intent("EMPTY_DRAFT_CONTINUATION", "CONTINUE_ONCE", id); err != nil {
		return err
	}
	transferred := []publicationAsset{}
	all := append([]publicationAsset{}, plan.Assets...)
	for _, asset := range all {
		if err := publicationReadback(ctx, p, plan, id, true, transferred); err != nil {
			return fmt.Errorf("HOLD before transfer: %w", err)
		}
		file, err := publicationAssetReader(root, asset, plan.Assets)
		if err != nil {
			return errors.New("HOLD: frozen asset unavailable")
		}
		if err := verifyPublicationLatestPrestate(ctx, p, a); err != nil {
			_ = file.Close()
			return fmt.Errorf("HOLD before transfer: %w", err)
		}
		if err := intent("EXACT_ASSET_TRANSFER", asset.Name, id); err != nil {
			_ = file.Close()
			return err
		}
		stream := newPublicationTransfer(file, asset.Size)
		err = p.Upload(ctx, id, asset, stream)
		matches := stream.finish(asset.SHA256)
		err = errors.Join(err, file.Close())
		if err != nil {
			var status *publicationUploadHTTPError
			if errors.As(err, &status) && status != nil && status.statusCode >= 100 && status.statusCode <= 599 {
				return fmt.Errorf("HOLD: asset write failed or ambiguous (HTTP %d); no retry", status.statusCode)
			}
			return errors.New("HOLD: asset write failed or ambiguous; no retry")
		}
		if !matches {
			return errors.New("HOLD: transferred bytes differ from the frozen asset")
		}
		transferred = append(transferred, asset)
	}
	staged, err := publicationReadbackState(ctx, p, plan, id, true, all)
	if err != nil {
		return fmt.Errorf("HOLD independent readback: %w", err)
	}
	stagedIDs := make(map[string]int64, len(staged.Release.Assets))
	for _, asset := range staged.Release.Assets {
		stagedIDs[asset.Name] = asset.ID
	}
	if err := verifyPublicationLatestPrestate(ctx, p, a); err != nil {
		return fmt.Errorf("HOLD before publication: %w", err)
	}
	if publicDocs != nil {
		identities, err := json.Marshal(stagedIDs)
		if err != nil {
			return err
		}
		if err := intent("VERIFIED_STAGING", string(identities), id); err != nil {
			return err
		}
	}
	if err := intent("PUBLICATION", "PUBLISH_ONCE", id); err != nil {
		return err
	}
	if err := p.Publish(ctx, id, plan); err != nil {
		return errors.New("HOLD: publication write failed or ambiguous; no retry")
	}
	if publicDocs != nil {
		state, err := p.InspectRelease(ctx, plan, id)
		if err != nil || state.Release == nil || state.Release.ID != id ||
			state.Release.Draft || state.Release.Tag != plan.Tag {
			return errors.New("HOLD: public release state unconfirmed; read-only reconciliation required")
		}
		action := "VERIFIED_PUBLIC_RELEASE"
		_, timeErr := time.Parse(time.RFC3339, state.Release.PublishedAt)
		if timeErr == nil {
			action += " " + state.Release.PublishedAt
		}
		if err := intent("PUBLISHED", action, id); err != nil {
			return err
		}
		if timeErr != nil {
			return errors.New("PUBLISHED: provider did not return a valid publication time")
		}
	}
	if _, err := completePublicationReadback(ctx, p, plan, id, all, stagedIDs, publicDocs); err != nil {
		return err
	}
	if publicDocs != nil {
		return intent("COMPLETED", "VERIFIED_PUBLIC_ASSETS_AND_DOCUMENTATION", id)
	}
	if a.regularLatest() {
		return intent("FINAL_READBACK", "VERIFIED_PUBLIC_REGULAR_LATEST", id)
	}
	return intent("FINAL_READBACK", "VERIFIED_PUBLIC_PRERELEASE", id)
}

func completePublicationReadback(ctx context.Context, p publicationReadProvider, plan publicationPlan, id int64, all []publicationAsset, stagedIDs map[string]int64, publicDocs func(context.Context, publicationPlan) error) (remotePublicationState, error) {
	verifyProviderBytes := publicDocs == nil
	if _, err := publicationFinalReadbackState(ctx, p, plan, id, all, stagedIDs, verifyProviderBytes); err != nil {
		return remotePublicationState{}, fmt.Errorf("HOLD final readback: %w", err)
	}
	for _, asset := range all {
		stream, err := p.ReadPublicAsset(ctx, plan, asset)
		if err != nil {
			return remotePublicationState{}, errors.New("HOLD public download unavailable")
		}
		digest, size, err := publicationHash(stream, asset.Size)
		if err != nil || size != asset.Size || digest != asset.SHA256 {
			return remotePublicationState{}, errors.New("HOLD public download byte parity failed")
		}
	}
	if publicDocs != nil {
		if err := publicDocs(ctx, plan); err != nil {
			return remotePublicationState{}, fmt.Errorf("PUBLISHED: G5 public documentation readback failed: %w", err)
		}
	}
	return publicationFinalReadbackState(ctx, p, plan, id, all, stagedIDs, verifyProviderBytes)
}

func publicationFinalReadbackState(ctx context.Context, p publicationReadProvider, plan publicationPlan, id int64, assets []publicationAsset, stagedIDs map[string]int64, verifyBytes bool) (remotePublicationState, error) {
	state, err := publicationReadbackStateWithBytes(ctx, p, plan, id, false, assets, verifyBytes)
	if err != nil {
		return state, err
	}
	for _, asset := range state.Release.Assets {
		if stagedIDs[asset.Name] != asset.ID {
			return state, errors.New("remote asset identity changed after staging")
		}
	}
	return state, nil
}

func runPublication(arguments []string, mode string) error {
	return runPublicationWithPublicReader(arguments, mode, newPublicReleaseReader())
}

func runPublicationWithPublicReader(arguments []string, mode string, qualityReader *githubPublication) error {
	flags := flag.NewFlagSet("publication-"+mode, flag.ContinueOnError)
	root := flags.String("root", "", "exact clean source checkout")
	dir := flags.String("dir", "", "verified evidence directory (new directory for download)")
	authPath := flags.String("authorization", "", "externally approved authorization JSON")
	anchor := flags.String("authorization-sha256", "", "external authorization SHA-256")
	output := flags.String("output", "", "new plan output or attempt journal")
	manifestPath := flags.String("publication-manifest", "", "unchanged original plan for an authorized empty-draft continuation")
	lifecyclePath := flags.String("lifecycle-evidence", "", "original lifecycle evidence bound by publication authorization")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *authPath == "" {
		return errors.New("publication requires dir, authorization and no positional arguments")
	}
	a, continuation, original, err := readPublicationRequest(*authPath, *anchor, *manifestPath)
	if err != nil {
		return err
	}
	if a.Schema != publicationAuthorizationV3 || *lifecyclePath == "" ||
		(continuation != nil && continuation.Schema != continueAuthorizationV3) {
		return errors.New("G4: new attempts require lifecycle-bound publication authorization and evidence")
	}
	if a.reclassification() != (mode == "reclassification") ||
		(mode == "reclassification" && continuation != nil) {
		return errors.New("G4: metadata reclassification requires its separate read-only preflight and exact original release binding")
	}
	gates := func(assets []publicationAsset) error {
		data, err := publicationReadFile(*lifecyclePath)
		if err != nil {
			return fmt.Errorf("G4: cannot read lifecycle evidence: %w", err)
		}
		frozenAt, tree, err := verifyLifecycleSource(*root, a, mode != "pretag")
		if err != nil {
			return err
		}
		policy, err := publicationGit(*root, "show", a.SourceCommit+":docs/adr/product-metadata.md")
		if err != nil {
			return errors.New("G2: cannot read the frozen platform ADR")
		}
		claims, err := lifecyclePlatformClaims(string(policy))
		if err != nil {
			return err
		}
		if err := verifyLifecycleEvidence(data, a, tree, frozenAt, assets, claims); err != nil {
			return err
		}
		var evidence lifecycleEvidence
		if err := strictPublicationBytes(data, &evidence); err != nil {
			return err
		}
		if err := verifyNativeArchiveOriginals(*dir, a, evidence.Native); err != nil {
			return err
		}
		decision, err := releaseIntegration(evidence.Integration, a.releaseSubject(tree))
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		for _, proof := range decision.Runs {
			if err := verifyReleaseWorkflow(ctx, qualityReader, *root, proof); err != nil {
				return err
			}
		}
		_, err = readReleaseDocumentProjection(data, *root, a.SourceCommit)
		return err
	}
	if mode == "pretag" {
		if continuation != nil || *root == "" || *output != "" {
			return errors.New("release-pretag requires an exact untagged source and accepts no continuation or output")
		}
		assets, err := verifiedPublicationAssets(*dir, a.Version, a.SourceCommit, a.ManifestSHA256, a.IndexSHA256)
		if err != nil {
			return err
		}
		assetJSON, err := supplyJSON(assets)
		if err != nil || supplyDigest(assetJSON) != a.AssetsSHA256 {
			return errors.New("G3: asset projection differs from the authorized release")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := qualityReader.verifyEvidenceOrigin(ctx, a); err != nil {
			return fmt.Errorf("G3: candidate origin: %w", err)
		}
		if err := gates(assets); err != nil {
			return err
		}
		fmt.Println("CANDIDATE_VALIDATED")
		return nil
	}
	approval := a.OriginalApproval
	if continuation != nil {
		approval = continuation.OriginalApproval
	}
	if mode == "download" || mode == "publish" {
		provider, err := newGitHubPublication(a, *anchor)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
		defer cancel()
		if err := provider.checkAttempt(ctx, approval); err != nil {
			return err
		}
		if mode == "download" {
			if *root != "" || *output != "" {
				return errors.New("download accepts no source/output")
			}
			data, err := publicationReadFile(*lifecyclePath)
			if err != nil || supplyDigest(data) != a.LifecycleSHA256 {
				return errors.New("G4: lifecycle evidence digest mismatch")
			}
			return provider.downloadEvidence(ctx, a, *dir)
		}
		if *root == "" || *output == "" {
			return errors.New("publish requires source and new journal")
		}
		plan, err := preparePublicationRequest(*root, *dir, a, *anchor, continuation, original)
		if err != nil {
			return err
		}
		if err := provider.verifyEvidenceOrigin(ctx, a); err != nil {
			return err
		}
		qualityReader = provider
		publicDocs := func(ctx context.Context, plan publicationPlan) error {
			data, err := publicationReadFile(*lifecyclePath)
			if err != nil || supplyDigest(data) != a.LifecycleSHA256 {
				return errors.New("original documentation projection unavailable")
			}
			projection, err := readReleaseDocumentProjection(data, *root, a.SourceCommit)
			if err != nil {
				return err
			}
			return verifyPublicReleaseDocumentation(ctx, provider, plan, projection)
		}
		if continuation != nil {
			return executePublicationAttempt(ctx, provider, plan, *dir, *output, continuation.ReleaseID, *anchor, gates, publicDocs)
		}
		return executePublicationAttempt(ctx, provider, plan, *dir, *output, 0, *anchor, gates, publicDocs)
	}
	if mode != "preflight" && mode != "reclassification" || *root == "" || *output == "" {
		return errors.New("preflight requires source and new plan output")
	}
	plan, err := preparePublicationRequest(*root, *dir, a, *anchor, continuation, original)
	if err != nil {
		return err
	}
	if err := gates(plan.Assets); err != nil {
		return err
	}
	data, err := supplyJSON(plan)
	if continuation != nil {
		data, err = supplyJSON(publicationContinuationPlan{"flashgate-publication-continuation-plan/v1", *continuation, *anchor})
	}
	if err != nil {
		return err
	}
	if err := rejectSymlinkParents(filepath.Dir(*output)); err != nil {
		return err
	}
	return writeReleaseNotes(*output, string(data))
}

// Read-only preparation for human review. These observed values do not grant
// authority: manifest/index anchors must already be independently trusted.
func runPublicationInventory(arguments []string) error {
	flags := flag.NewFlagSet("publication-inventory", flag.ContinueOnError)
	dir := flags.String("dir", "", "complete evidence bundle")
	value := flags.String("version", "", "expected VERSION")
	commit := flags.String("commit", "", "expected source commit")
	mh := flags.String("manifest-sha256", "", "external candidate manifest anchor")
	ih := flags.String("index-sha256", "", "external evidence index anchor")
	output := flags.String("output", "", "new asset inventory JSON output")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" || *output == "" {
		return errors.New("publication inventory requires dir, new output and no positional arguments")
	}
	assets, err := verifiedPublicationAssets(*dir, *value, *commit, *mh, *ih)
	if err != nil {
		return err
	}
	data, err := supplyJSON(assets)
	if err != nil {
		return err
	}
	if err := rejectSymlinkParents(filepath.Dir(*output)); err != nil {
		return err
	}
	return writeReleaseNotes(*output, string(data))
}
