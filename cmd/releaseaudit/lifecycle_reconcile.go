package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"path/filepath"
	"strings"
	"time"
)

type publicationJournalRow struct {
	Plan, Phase, Action string
	Authorization       string
	ReleaseID           int64
}

func consumedPublication(data []byte, planHash, authorization string, assets []publicationAsset) (int64, map[string]int64, string, error) {
	var releaseID int64
	var stagedID int64
	var ids map[string]int64
	var publishedAt string
	published := false
	for _, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		var row publicationJournalRow
		if strictPublicationBytes(line, &row) != nil || row.Plan != planHash || row.Authorization != authorization {
			return 0, nil, "", errors.New("publication journal identity mismatch")
		}
		switch row.Phase {
		case "VERIFIED_STAGING":
			if ids != nil || releaseID != 0 || row.ReleaseID < 1 ||
				strictPublicationBytes([]byte(row.Action), &ids) != nil || len(ids) != len(assets) {
				return 0, nil, "", errors.New("original staging identity unavailable")
			}
			seen := make(map[int64]bool)
			for _, asset := range assets {
				id := ids[asset.Name]
				if id < 1 || seen[id] {
					return 0, nil, "", errors.New("original staged asset IDs are incomplete or duplicate")
				}
				seen[id] = true
			}
			stagedID = row.ReleaseID
		case "PUBLICATION":
			if releaseID != 0 || stagedID < 1 || row.ReleaseID != stagedID || row.Action != "PUBLISH_ONCE" {
				return 0, nil, "", errors.New("original one-shot publication intent unavailable")
			}
			releaseID = row.ReleaseID
		case "PUBLISHED":
			if releaseID < 1 || row.ReleaseID != releaseID || published {
				return 0, nil, "", errors.New("original publication readback identity mismatch")
			}
			action, at, _ := strings.Cut(row.Action, " ")
			if action != "VERIFIED_PUBLIC_RELEASE" {
				return 0, nil, "", errors.New("invalid publication readback record")
			}
			if at != "" {
				if _, err := time.Parse(time.RFC3339, at); err != nil {
					return 0, nil, "", err
				}
			}
			publishedAt, published = at, true
		case "COMPLETED":
			return 0, nil, "", errors.New("attempt already has a terminal completion record")
		default:
			if stagedID != 0 {
				return 0, nil, "", errors.New("unexpected record after verified staging")
			}
		}
	}
	if releaseID == 0 {
		return 0, nil, "", errors.New("no consumed publication intent in original journal")
	}
	return releaseID, ids, publishedAt, nil
}

type releaseCompletion struct {
	Schema              string           `json:"schema"`
	Status              string           `json:"status"`
	Tag                 string           `json:"tag"`
	SourceCommit        string           `json:"sourceCommit"`
	PublishedAt         string           `json:"publishedAt"`
	PlanSHA256          string           `json:"planSha256"`
	JournalSHA256       string           `json:"journalSha256"`
	AuthorizationSHA256 string           `json:"authorizationSha256"`
	LifecycleSHA256     string           `json:"lifecycleSha256"`
	ReleaseID           int64            `json:"releaseId"`
	AssetIDs            map[string]int64 `json:"assetIds"`
}

func reconcilePublishedRelease(ctx context.Context, provider publicationReadProvider, plan publicationPlan, anchor, planHash, journalHash string, journal []byte, publicDocs func(context.Context, publicationPlan) error) (releaseCompletion, error) {
	var completion releaseCompletion
	planBytes, err := supplyJSON(plan)
	if publicDocs == nil || err != nil || supplyDigest(planBytes) != planHash {
		return completion, errors.New("original publication plan or public documentation verifier unavailable")
	}
	if !hashPattern.MatchString(journalHash) || supplyDigest(journal) != journalHash {
		return completion, errors.New("original publication journal digest mismatch")
	}
	id, assetIDs, publishedAt, err := consumedPublication(journal, planHash, anchor, plan.Assets)
	if err != nil {
		return completion, err
	}
	state, err := completePublicationReadback(ctx, provider, plan, id, plan.Assets, assetIDs, publicDocs)
	if err != nil {
		return completion, err
	}
	if publishedAt != "" && publishedAt != state.Release.PublishedAt {
		return completion, errors.New("original publication timestamp differs")
	}
	return releaseCompletion{
		Schema: "flashgate-release-completion/v1", Status: "COMPLETED",
		Tag: plan.Tag, SourceCommit: plan.Authorization.SourceCommit, PublishedAt: state.Release.PublishedAt,
		PlanSHA256: planHash, JournalSHA256: journalHash, AuthorizationSHA256: anchor,
		LifecycleSHA256: plan.Authorization.LifecycleSHA256, ReleaseID: id, AssetIDs: assetIDs,
	}, nil
}

func runPublicationReconcile(args []string) error {
	flags := flag.NewFlagSet("publication-reconcile", flag.ContinueOnError)
	root := flags.String("root", "", "clean frozen source checkout")
	auth := flags.String("authorization", "", "original consumed authorization")
	anchor := flags.String("authorization-sha256", "", "original authorization digest")
	original := flags.String("publication-manifest", "", "original create plan for continuation attempts")
	planPath := flags.String("plan", "", "exact consumed publication plan (the original create plan for continuations)")
	lifecycle := flags.String("lifecycle-evidence", "", "original lifecycle evidence")
	journalPath := flags.String("journal", "", "original consumed one-shot journal")
	journalHash := flags.String("journal-sha256", "", "trusted original journal digest")
	output := flags.String("output", "", "new completion report path")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *root == "" || *output == "" {
		return errors.New("publication-reconcile requires the frozen source and a fresh output")
	}
	a, continuation, originalPlan, err := readPublicationRequest(*auth, *anchor, *original)
	if err != nil {
		return err
	}
	if a.Schema != publicationAuthorizationV3 || a.reclassification() {
		return errors.New("reconciliation requires an original lifecycle publication attempt")
	}
	rawPlan, err := publicationReadFile(*planPath)
	var plan publicationPlan
	if err != nil || strictPublicationBytes(rawPlan, &plan) != nil {
		return errors.New("original publication plan unavailable")
	}
	planHash := supplyDigest(rawPlan)
	expectedAnchor := *anchor
	if continuation != nil {
		expectedAnchor = originalPlan.AuthorizationSHA256
		if continuation.PlanSHA256 != planHash {
			return errors.New("continuation original plan digest mismatch")
		}
	}
	canonical, err := supplyJSON(plan)
	expectedAuth, authErr := supplyJSON(a)
	actualAuth, actualErr := supplyJSON(plan.Authorization)
	assets, assetErr := supplyJSON(plan.Assets)
	if err != nil || authErr != nil || actualErr != nil || assetErr != nil ||
		!bytes.Equal(canonical, rawPlan) || !bytes.Equal(expectedAuth, actualAuth) ||
		plan.Schema != "flashgate-publication-manifest/v1" || plan.AuthorizationSHA256 != expectedAnchor ||
		plan.Tag != "v"+a.Version || len(plan.Assets) != 5 || supplyDigest(assets) != a.AssetsSHA256 ||
		supplyDigest([]byte(plan.Notes)) != a.NotesSHA256 {
		return errors.New("consumed publication plan differs from the original authority")
	}
	journal, err := publicationReadFile(*journalPath)
	if err != nil {
		return err
	}
	if continuation != nil {
		releaseID, _, _, err := consumedPublication(journal, planHash, *anchor, plan.Assets)
		if err != nil || releaseID != continuation.ReleaseID {
			return errors.New("continuation release ID differs from the consumed attempt")
		}
	}
	evidence, err := publicationReadFile(*lifecycle)
	if err != nil || supplyDigest(evidence) != a.LifecycleSHA256 {
		return errors.New("original lifecycle evidence unavailable or mismatched")
	}
	if _, err := publicationSource(*root, a); err != nil {
		return err
	}
	projection, err := readReleaseDocumentProjection(evidence, *root, a.SourceCommit)
	if err != nil {
		return err
	}
	if err := rejectSymlinkParents(filepath.Dir(*output)); err != nil {
		return err
	}
	reader := newPublicReleaseReader()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	result, err := reconcilePublishedRelease(ctx, reader, plan, *anchor, planHash, *journalHash, journal,
		func(ctx context.Context, plan publicationPlan) error {
			return verifyPublicReleaseDocumentation(ctx, reader, plan, projection)
		})
	if err != nil {
		return err
	}
	data, err := supplyJSON(result)
	if err != nil {
		return err
	}
	return writeReleaseNotes(*output, string(data))
}
