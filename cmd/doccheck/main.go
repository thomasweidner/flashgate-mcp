// Command doccheck validates maintained documentation without changing the source tree.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
)

func main() {
	root := flag.String("root", ".", "repository root")
	inventory := flag.Bool("benchmark-inventory", false, "print the derived benchmark inventory without editing documentation")
	operations := flag.Bool("operation-inventory", false, "print the derived operation selector inventory without editing documentation")
	releaseVersion := flag.String("package-version", "", "check downloads for the given canonical release version")
	releaseChannel := flag.String("publication-channel", "", "documentation check for regular, prerelease or unclassified candidate publication")
	releaseOnly := flag.Bool("downloads-only", false, "inspect the frozen release downloads without rerunning the documentation suite")
	var extraReleaseDocuments []string
	flag.Func("release-document", "include another affected docs/ Markdown file in the release projection", func(name string) error {
		extraReleaseDocuments = append(extraReleaseDocuments, name)
		return nil
	})
	flag.Parse()
	if *operations && flag.NArg() == 0 {
		fmt.Print(renderOperationInventory())
		return
	}
	result := newReport()
	if !*releaseOnly {
		result = checkRepository(*root)
	}
	if *inventory && flag.NArg() == 0 {
		if result.benchmarkInventory != "" {
			fmt.Print(result.benchmarkInventory)
			return
		}
		result.Findings = append(result.Findings, finding{Path: benchmarkGuide, Rule: "BENCHMARK_INVENTORY", Detail: "No bound benchmark inventory is available."})
	}
	if !*releaseOnly {
		result.Findings = append(result.Findings, checkRuntime(*root)...)
	}
	if *releaseVersion != "" || *releaseChannel != "" || *releaseOnly || len(extraReleaseDocuments) != 0 {
		release, findings := releaseDocumentation(*root, *releaseVersion, *releaseChannel, extraReleaseDocuments)
		result.Release = release
		result.Findings = append(result.Findings, findings...)
	}
	if flag.NArg() != 0 {
		result.Findings = append(result.Findings, finding{Rule: "ARGUMENTS", Detail: "Unexpected positional arguments."})
	}
	result.Status = "PASS"
	if len(result.Findings) != 0 {
		result.Status = "FAIL"
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Documentation report serialization failed.")
		os.Exit(1)
	}
	fmt.Println(string(encoded))
	if result.Status != "PASS" {
		os.Exit(1)
	}
}
