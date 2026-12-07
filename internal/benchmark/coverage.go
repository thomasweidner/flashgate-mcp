package benchmark

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomasweidner/flashgate-mcp/internal/mcptest"
)

// HistoricalBaselinePlatform checks the artifact under its original V1
// contract before it can enter the documentation inventory.
func HistoricalBaselinePlatform(path string) (string, error) {
	result, _, err := loadValidatedBaselineArtifact(path, filepath.Join(filepath.Dir(path), "budgets.json"))
	if err != nil {
		return "", err
	}
	return result.OS + "-" + result.Architecture, nil
}

// ReferenceScenario describes a scenario after the runner's workflow, semantic
// reference and budget bindings have all been validated. It describes the
// executable contract and carries no evidence of a measured run.
type ReferenceScenario struct {
	Name, Profile string
	Requests      []ReferenceRequest
}

// ReferenceRequest preserves the distinct semantic, native and wire bindings
// of one request or individually admitted result alternative.
type ReferenceRequest struct {
	Position                    int
	Identity                    mcptest.OperationIdentity
	Operation, OperationVariant string
	Wire                        WireIdentity
}

// ReferenceInventory projects the same bound scenarios used by the V2 runner
// and artifact verifier, including standalone startup and catalog scenarios.
func ReferenceInventory(contractDir string) ([]ReferenceScenario, error) {
	contract, err := loadV2Contract(contractDir)
	if err != nil {
		return nil, err
	}
	return contract.referenceInventory(), nil
}

func (contract v2Contract) referenceInventory() []ReferenceScenario {
	inventory := make([]ReferenceScenario, 0, len(contract.scenarios))
	for key, scenario := range contract.scenarios {
		entry := ReferenceScenario{Name: key.name, Profile: key.profile}
		for index, call := range scenario.bound {
			for result := &call; result != nil; result = result.alternate {
				entry.Requests = append(entry.Requests, ReferenceRequest{
					Position: index + 1, Identity: result.expectation.Identity,
					Operation: result.audit.Operation, OperationVariant: result.audit.Variant,
					Wire: result.wire.Identity,
				})
			}
		}
		inventory = append(inventory, entry)
	}
	slices.SortFunc(inventory, func(left, right ReferenceScenario) int {
		if order := strings.Compare(left.Name, right.Name); order != 0 {
			return order
		}
		return strings.Compare(left.Profile, right.Profile)
	})
	return inventory
}
