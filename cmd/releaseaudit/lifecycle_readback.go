package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thomasweidner/flashgate-mcp/internal/releasedocs"
)

var publicReleaseDocuments = []string{
	"README.md", "CHANGELOG.md", "docs/client-setup.md", "docs/configuration.md",
	"docs/adr/product-metadata.md", "docs/protocol.md", "docs/tools.md",
	"docs/migration.md", "docs/prerelease-publication.md", "docs/build-metadata.md", "SECURITY.md",
}

type publicReleaseDocumentReader interface {
	ReadPublicDocument(context.Context, publicationPlan, string, bool) (io.ReadCloser, error)
}

func validateReleaseDocuments(documents map[string]string) error {
	if len(documents) < len(publicReleaseDocuments) || len(documents) > 64 {
		return errors.New("G2: incomplete release documentation projection")
	}
	for _, name := range publicReleaseDocuments {
		if !hashPattern.MatchString(documents[name]) {
			return fmt.Errorf("G2: missing reviewed document %s", name)
		}
	}
	for name, digest := range documents {
		if publicationEvidencePath(name) != nil || !hashPattern.MatchString(digest) ||
			(name != "README.md" && name != "CHANGELOG.md" && name != "SECURITY.md" &&
				(!strings.HasPrefix(name, "docs/") || !strings.HasSuffix(name, ".md"))) {
			return errors.New("G2: invalid reviewed documentation projection")
		}
	}
	return nil
}

func readReleaseDocumentProjection(data []byte, root, source string) (map[string]string, error) {
	var evidence lifecycleEvidence
	var report releaseDocumentationResult
	if strictPublicationBytes(data, &evidence) != nil ||
		json.Unmarshal(evidence.Documentation, &report) != nil {
		return nil, errors.New("G2: cannot read the original documentation projection")
	}
	if err := validateReleaseDocuments(report.Release.Documents); err != nil {
		return nil, err
	}
	for name, digest := range report.Release.Documents {
		expected, err := publicationGit(root, "show", source+":"+name)
		if err != nil || len(expected) == 0 || supplyDigest(expected) != digest {
			return nil, fmt.Errorf("G2: frozen documentation differs for %s", name)
		}
	}
	return report.Release.Documents, nil
}

func verifyPublicReleaseDocumentation(ctx context.Context, reader publicReleaseDocumentReader, plan publicationPlan, projection map[string]string) error {
	if err := validateReleaseDocuments(projection); err != nil {
		return err
	}
	read := func(name string, main bool) ([]byte, error) {
		stream, err := reader.ReadPublicDocument(ctx, plan, name, main)
		if err != nil {
			return nil, fmt.Errorf("public documentation unavailable for %s", name)
		}
		data, err := io.ReadAll(io.LimitReader(stream, maximumChangelogSize+1))
		if errors.Join(err, stream.Close()) != nil || len(data) == 0 || len(data) > maximumChangelogSize {
			return nil, fmt.Errorf("public documentation unreadable for %s", name)
		}
		return data, nil
	}
	for name, digest := range projection {
		data, err := read(name, false)
		if err != nil {
			return err
		}
		if supplyDigest(data) != digest {
			return fmt.Errorf("public documentation differs for %s", name)
		}
	}
	readme, err := read("README.md", true)
	if err != nil {
		return err
	}
	guide, err := read("docs/client-setup.md", true)
	if err != nil {
		return err
	}
	return verifyPublicReleaseEntry(string(readme), string(guide), plan)
}

func verifyPublicReleaseEntry(readme, guide string, plan publicationPlan) error {
	channel := "prerelease"
	if plan.Authorization.regularLatest() {
		channel = "regular"
	}
	guideVersion, err := releasedocs.DownloadVersion(readme, plan.Authorization.Version, channel)
	if err != nil {
		return fmt.Errorf("public main README: %w", err)
	}
	if err := errors.Join(releasedocs.CheckQuickstart(readme, guide, guideVersion)...); err != nil {
		return fmt.Errorf("public main installation guide: %w", err)
	}
	return nil
}

func newPublicReleaseReader() *githubPublication {
	client := &http.Client{Timeout: time.Minute, CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return &githubPublication{client: client, api: githubAPI, readOnly: true}
}

func (g *githubPublication) ReadPublicDocument(ctx context.Context, plan publicationPlan, name string, main bool) (io.ReadCloser, error) {
	if plan.Tag != "v"+plan.Authorization.Version || validatePublicationAuthorization(plan.Authorization) != nil ||
		publicationEvidencePath(name) != nil {
		return nil, errors.New("invalid public documentation identity")
	}
	client := *g.client
	client.Jar = nil
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	ref := "refs/tags/" + url.PathEscape(plan.Tag)
	if main {
		ref = "refs/heads/main"
	}
	endpoint := "https://raw.githubusercontent.com/" + publicationRepository + "/" + ref + "/" + name
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errors.New("invalid public documentation request")
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("public documentation transport failed")
	}
	if response.StatusCode != http.StatusOK {
		return nil, errors.Join(errors.New("public documentation read failed"), response.Body.Close())
	}
	return response.Body, nil
}
