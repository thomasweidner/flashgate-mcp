package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

const publicationChecksumsName = "SHA256SUMS"
const publicationCandidateManifest = "candidate/candidate-manifest.json"

func readPublicationCandidate(root *os.Root, anchor string) (candidateManifest, error) {
	var manifest candidateManifest
	data, err := supplyRead(root, publicationCandidateManifest)
	if err != nil {
		return manifest, err
	}
	if !hashPattern.MatchString(anchor) || supplyDigest(data) != anchor {
		return manifest, errors.New("publication candidate manifest digest mismatch")
	}
	if err := strictCandidateBytes(data, &manifest); err != nil {
		return manifest, err
	}
	if manifest.Schema != candidateSchema || validateCandidateIdentity(manifest.Version, manifest.SourceCommitSHA) != nil || len(manifest.Records) != len(candidateTargets) {
		return manifest, errors.New("complete canonical candidate identity required for distribution")
	}
	for i, target := range candidateTargets {
		record := manifest.Records[i]
		archive, checksum, verifier, compare, leak := candidateNames(manifest.Version, target)
		if record.Schema != recordSchema || record.Version != manifest.Version || record.SourceCommitSHA != manifest.SourceCommitSHA ||
			record.Platform != target.Platform || record.Architecture != target.Architecture ||
			record.Archive != archive || record.Checksum != checksum || record.VerificationEvidence != verifier ||
			record.CompareReport != compare || record.LeakReport != leak {
			return manifest, errors.New("invalid original candidate record identity")
		}
	}
	return manifest, nil
}

func verifyPublicationArchiveEvidence(root *os.Root, record candidateRecord, archiveHash string, verifyReport func([]byte, string, string, string) error) error {
	checksum, err := supplyRead(root, "candidate/"+record.Checksum)
	if err != nil {
		return err
	}
	checksumHash := supplyDigest(checksum)
	if checksumHash != record.ChecksumSHA256 || string(checksum) != archiveHash+"  "+record.Archive+"\n" {
		return errors.New("publication original checksum binding mismatch")
	}
	report, err := supplyRead(root, "candidate/"+record.LeakReport)
	if err != nil {
		return err
	}
	if supplyDigest(report) != record.LeakSHA256 {
		return errors.New("publication original leak report digest mismatch")
	}
	return verifyReport(report, record.Archive, archiveHash, checksumHash)
}

// Project only byte-bound v2 evidence. The public checksum asset is virtual.
func publicationAssets(dir, manifestHash string) ([]publicationAsset, error) {
	root, err := supplyOpen(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	manifest, err := readPublicationCandidate(root, manifestHash)
	if err != nil {
		return nil, err
	}
	archives := make([]publicationAsset, 0, len(candidateTargets))
	for _, record := range manifest.Records {
		name := record.Archive
		path := "candidate/" + name
		file, err := supplyRegularOpen(root, path, maximumSupplyArchiveSize)
		if err != nil {
			return nil, err
		}
		digest, size, err := publicationHash(file, maximumSupplyArchiveSize)
		if err != nil || size < 1 || digest != record.ArtifactSHA256 {
			return nil, errors.New("original archive hash mismatch")
		}
		if err := verifyPublicationArchiveEvidence(root, record, digest, verifyCandidateLeakReport); err != nil {
			return nil, err
		}
		archives = append(archives, publicationAsset{name, path, size, digest})
	}
	return publicationDistributionAssets(archives)
}

func publicationDistributionAssets(archives []publicationAsset) ([]publicationAsset, error) {
	sort.Slice(archives, func(i, j int) bool { return archives[i].Name < archives[j].Name })
	sums, err := publicationChecksumBytes(archives)
	if err != nil {
		return nil, err
	}
	assets := append(archives, publicationAsset{publicationChecksumsName, "", int64(len(sums)), supplyDigest(sums)})
	sort.Slice(assets, func(i, j int) bool { return assets[i].Name < assets[j].Name })
	return assets, nil
}

func publicationChecksumBytes(archives []publicationAsset) ([]byte, error) {
	if len(archives) != len(candidateTargets) {
		return nil, errors.New("exactly four archive checksums required")
	}
	var out strings.Builder
	previous := ""
	for _, asset := range archives {
		if !hashPattern.MatchString(asset.SHA256) || asset.Name <= previous || strings.ContainsAny(asset.Name, "/\\:\r\n\t ") || !(strings.HasSuffix(asset.Name, ".zip") || strings.HasSuffix(asset.Name, ".tar.gz")) {
			return nil, errors.New("noncanonical checksum identity or ordering")
		}
		out.WriteString(asset.SHA256 + "  " + asset.Name + "\n")
		previous = asset.Name
	}
	return []byte(out.String()), nil
}

func publicationGeneratedChecksums(assets []publicationAsset) ([]byte, error) {
	var archives []publicationAsset
	for _, asset := range assets {
		if asset.Name != publicationChecksumsName {
			archives = append(archives, asset)
		}
	}
	sort.Slice(archives, func(i, j int) bool { return archives[i].Name < archives[j].Name })
	return publicationChecksumBytes(archives)
}

func publicationChecksumReader(asset publicationAsset, assets []publicationAsset) (io.ReadCloser, error) {
	data, err := publicationGeneratedChecksums(assets)
	if err != nil || asset.Name != publicationChecksumsName || asset.Path != "" || int64(len(data)) != asset.Size || supplyDigest(data) != asset.SHA256 {
		return nil, errors.New("generated checksum asset binding mismatch")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// Only SHA256SUMS may have no evidence path. Its generated bytes must match
// the same size and hash included in the approved asset inventory.
func publicationAssetReader(root *os.Root, asset publicationAsset, assets []publicationAsset) (io.ReadCloser, error) {
	if asset.Name == publicationChecksumsName {
		return publicationChecksumReader(asset, assets)
	}
	if asset.Path != "candidate/"+asset.Name || asset.Size <= 0 || asset.Size > maximumSupplyArchiveSize {
		return nil, errors.New("archive source path mismatch")
	}
	file, err := supplyRegularOpen(root, asset.Path, asset.Size)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || info.Size() != asset.Size {
		return nil, errors.Join(errors.New("archive source size mismatch"), err, file.Close())
	}
	return file, nil
}

// A consumer validates every checksum record's canonical shape and identity,
// but only opens its selected archive. Hashes are integrity, not authentication.
func verifySelectedPublication(dir, value, platform, architecture string) error {
	if validateCandidateIdentity(value, strings.Repeat("0", 40)) != nil {
		return errors.New("canonical product version required")
	}
	target, err := targetFor(platform, architecture)
	if err != nil {
		return err
	}
	root, err := supplyOpen(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := supplyRead(root, publicationChecksumsName)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(candidateTargets))
	for _, candidate := range candidateTargets {
		name, _, _, _, _ := candidateNames(value, candidate)
		names = append(names, name)
	}
	sort.Strings(names)
	lines := strings.Split(string(data), "\n")
	if len(lines) != 5 || lines[4] != "" {
		return errors.New("exactly four LF-terminated checksum records required")
	}
	expected := map[string]string{}
	for i, name := range names {
		line := lines[i]
		if len(line) != 66+len(name) || !hashPattern.MatchString(line[:64]) || line[64:] != "  "+name {
			return errors.New("noncanonical checksum record")
		}
		expected[name] = line[:64]
	}
	name, _, _, _, _ := candidateNames(value, target)
	file, err := supplyRegularOpen(root, name, maximumSupplyArchiveSize)
	if err != nil {
		return err
	}
	digest, _, err := publicationHash(file, maximumSupplyArchiveSize)
	if err != nil || digest != expected[name] {
		return errors.New("selected archive checksum mismatch")
	}
	return nil
}

func runPublicationVerify(arguments []string) error {
	flags := flag.NewFlagSet("publication-verify", flag.ContinueOnError)
	dir := flags.String("dir", "", "directory containing selected archive and SHA256SUMS")
	value := flags.String("version", "", "expected VERSION")
	platform := flags.String("platform", "", "windows or linux")
	architecture := flags.String("architecture", "", "x64 or arm64")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || *dir == "" {
		return fmt.Errorf("publication verification requires dir and no positional arguments")
	}
	return verifySelectedPublication(*dir, *value, *platform, *architecture)
}
