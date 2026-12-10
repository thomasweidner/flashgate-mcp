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
	flag.Parse()
	if *operations && flag.NArg() == 0 {
		fmt.Print(renderOperationInventory())
		return
	}
	result := checkRepository(*root)
	if *inventory && flag.NArg() == 0 {
		if result.benchmarkInventory != "" {
			fmt.Print(result.benchmarkInventory)
			return
		}
		result.Findings = append(result.Findings, finding{Path: benchmarkGuide, Rule: "BENCHMARK_INVENTORY", Detail: "No bound benchmark inventory is available."})
	}
	result.Findings = append(result.Findings, checkRuntime(*root)...)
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
